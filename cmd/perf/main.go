// Command perf runs a reproducible ingest and query benchmark against a real
// PostgreSQL database. It creates an isolated temporary tenant, imports N
// synthetic VLESS share links through the production ingest pipeline, measures
// first-page query latency, and (by default) deletes the tenant afterwards.
//
// The report never prints database credentials: only the database host is
// shown. Exit status is non-zero if any step fails.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"

	"nodehub/internal/config"
	"nodehub/internal/ingest"
	ingeststore "nodehub/internal/ingest/storeadapter"
	"nodehub/internal/store"
)

const (
	// maxContentBytes mirrors the 20 MB ingest cap for a single snapshot and
	// keeps the synthetic corpus within the same envelope as a real import.
	maxContentBytes = 20 << 20
	cleanupTimeout  = 5 * time.Minute
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "perf: %v\n", err)
		os.Exit(1)
	}
}

func run() (err error) {
	var (
		nodes      = flag.Int("n", 100000, "number of synthetic nodes to ingest")
		chunkSize  = flag.Int("chunk-size", 100000, "max nodes per source snapshot (< 20 MiB cap)")
		dbOverride = flag.String("db", "", "override DATABASE_URL (never printed)")
		keep       = flag.Bool("keep", false, "keep the temporary tenant and sources after the run")
		limit      = flag.Int("limit", 50, "page size for the main query measurements (max 500)")
		iterations = flag.Int("iterations", 20, "timed measurements per query")
		exportRows = flag.Int("export-scan", 10000, "rows to scan sequentially via 500-row keyset cursor (0 to skip)")
	)
	flag.Parse()

	switch {
	case *nodes <= 0:
		return fmt.Errorf("-n must be positive")
	case *chunkSize <= 0:
		return fmt.Errorf("-chunk-size must be positive")
	case *iterations <= 0:
		return fmt.Errorf("-iterations must be positive")
	case *limit <= 0:
		return fmt.Errorf("-limit must be positive")
	case *limit > 500:
		return fmt.Errorf("-limit must be <= 500 (the store caps pages at 500)")
	case *exportRows < 0:
		return fmt.Errorf("-export-scan must be >= 0")
	}
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flag.Args(), " "))
	}

	// Setting the environment before config.Load lets .env still supply the
	// identity key while the flag wins for the database URL.
	if *dbOverride != "" {
		if err := os.Setenv("DATABASE_URL", *dbOverride); err != nil {
			return fmt.Errorf("set DATABASE_URL: %w", err)
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open store: %s", redactSecret(err.Error(), cfg.DatabaseURL))
	}
	defer st.Close()

	// Pre-validate every chunk size stays under the 20 MiB single-snapshot cap
	// before creating any tenant rows.
	chunks := make([]string, 0, (*nodes+*chunkSize-1)/(*chunkSize))
	totalContentBytes := 0
	for startIdx := 1; startIdx <= *nodes; startIdx += *chunkSize {
		count := *chunkSize
		if remaining := *nodes - startIdx + 1; remaining < count {
			count = remaining
		}
		chunk, err := generateContentRange(startIdx, count)
		if err != nil {
			return err
		}
		totalContentBytes += len(chunk)
		chunks = append(chunks, chunk)
	}

	tenantID := uuid.NewString()
	scope := store.TenantScope{TenantID: tenantID}
	tenants := store.NewTenantRepository(st)
	if err := tenants.EnsureDefault(ctx, store.Tenant{
		ID:     tenantID,
		Name:   "nodehub-perf",
		Slug:   "perf-" + tenantID,
		Status: "active",
	}); err != nil {
		return fmt.Errorf("create tenant: %w", err)
	}

	if !*keep {
		// Cleanup runs on a fresh context so Ctrl+C still removes the tenant.
		defer func() {
			fmt.Printf("cleanup: deleting temporary tenant %s...\n", tenantID)
			cleanupCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
			defer cancel()
			if cerr := tenants.Delete(cleanupCtx, scope); cerr != nil {
				fmt.Fprintf(os.Stderr, "perf: cleanup tenant %s: %v\n", tenantID, cerr)
				if err == nil {
					err = fmt.Errorf("cleanup tenant %s: %w", tenantID, cerr)
				}
				return
			}
			fmt.Printf("cleanup: deleted temporary tenant %s\n", tenantID)
		}()
	}

	sourceRepo := store.NewSourceRepository(st)
	sourceIDs := make([]string, 0, len(chunks))
	for i := range chunks {
		name := "perf"
		if len(chunks) > 1 {
			name = fmt.Sprintf("perf-%d", i+1)
		}
		src, err := sourceRepo.Create(ctx, scope, store.Source{
			Name:       name,
			Kind:       "manual",
			Visibility: "private",
			TrustClass: "T1",
			Enabled:    true,
		})
		if err != nil {
			return fmt.Errorf("create source %s: %w", name, err)
		}
		sourceIDs = append(sourceIDs, src.ID)
	}

	fmt.Println("NodeHub perf benchmark")
	fmt.Printf("  db host:     %s\n", dbHost(cfg.DatabaseURL))
	fmt.Printf("  nodes:       %d (%d snapshot chunks)\n", *nodes, len(chunks))
	fmt.Printf("  content:     %.1f MiB\n", float64(totalContentBytes)/(1<<20))
	fmt.Printf("  tenant:      %s\n", tenantID)
	fmt.Printf("  sources:     %d (first: %s)\n", len(sourceIDs), sourceIDs[0])
	fmt.Printf("  page limit:  %d\n", *limit)
	fmt.Printf("  iterations:  %d\n", *iterations)
	if *keep {
		fmt.Println("  keep:        yes (tenant and sources left in place)")
	}
	fmt.Println()
	fmt.Printf("importing %d synthetic nodes...\n", *nodes)

	svc := ingest.NewServiceWithSecretKey(ingeststore.New(st), []byte(cfg.TenantIdentityKey), []byte(cfg.NodeSecretKey), logger)
	var (
		totalNodes     int
		totalSightings int
		totalErrors    int
		firstRes       ingest.Result
		importDuration time.Duration
	)
	for i, chunk := range chunks {
		start := time.Now()
		res, importErr := svc.ImportContent(ctx, scope, sourceIDs[i], chunk)
		importDuration += time.Since(start)
		if importErr != nil {
			return fmt.Errorf("import chunk %d: %w", i+1, importErr)
		}
		if i == 0 {
			firstRes = res
		}
		totalNodes += res.Nodes
		totalSightings += res.Sightings
		totalErrors += res.Errors
	}

	nodesPerSec := 0.0
	if importDuration > 0 {
		nodesPerSec = float64(totalNodes) / importDuration.Seconds()
	}
	fmt.Println()
	fmt.Println("Import")
	fmt.Printf("  duration:    %.3f s\n", importDuration.Seconds())
	fmt.Printf("  nodes:       %d\n", totalNodes)
	fmt.Printf("  sightings:   %d\n", totalSightings)
	fmt.Printf("  errors:      %d\n", totalErrors)
	fmt.Printf("  throughput:  %.1f nodes/s\n", nodesPerSec)
	if totalNodes != *nodes || totalErrors != 0 {
		fmt.Fprintf(os.Stderr, "perf: warning: expected %d nodes and 0 errors, got %d nodes and %d errors\n",
			*nodes, totalNodes, totalErrors)
	}
	fmt.Println()

	fmt.Println("Reimport (idempotency on chunk 1)")
	start := time.Now()
	res2, reimportErr := svc.ImportContent(ctx, scope, sourceIDs[0], chunks[0])
	reimportDuration := time.Since(start)
	if reimportErr != nil {
		return fmt.Errorf("reimport: %w", reimportErr)
	}
	fmt.Printf("  duration:    %.3f s\n", reimportDuration.Seconds())
	fmt.Printf("  nodes:       %d\n", res2.Nodes)
	fmt.Printf("  sightings:   %d\n", res2.Sightings)
	fmt.Printf("  errors:      %d\n", res2.Errors)
	if res2.Nodes != firstRes.Nodes || res2.Sightings != firstRes.Sightings || res2.Errors != 0 {
		return fmt.Errorf("reimport changed result: first nodes/sightings/errors=%d/%d/%d, second=%d/%d/%d",
			firstRes.Nodes, firstRes.Sightings, firstRes.Errors, res2.Nodes, res2.Sightings, res2.Errors)
	}
	if !sameIDs(firstRes.NodeIDs, res2.NodeIDs) {
		return fmt.Errorf("reimport changed node identities (%d vs %d ids)", len(firstRes.NodeIDs), len(res2.NodeIDs))
	}
	fmt.Println("  identity:    stable (same node IDs, no duplicates)")
	fmt.Println()

	// Refresh planner statistics before measuring steady-state 300k queries so
	// PostgreSQL does not reuse pre-ingest reltuples (e.g. a small dev table)
	// and fall back to nested-loop sequential scans on `src:<uuid>`.
	if _, err := st.Pool().Exec(ctx, `ANALYZE nodes, sightings`); err != nil {
		return fmt.Errorf("analyze nodes and sightings: %w", err)
	}

	nodeRepo := store.NewNodeRepository(st)
	queries := []string{
		"vis:private",
		"proto:vless",
		"trust:T1",
		"src:" + sourceIDs[0],
		"h1",
	}

	mainTable := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(mainTable, "Queries (limit %d, %d timed iterations after 1 discarded warm-up)\n", *limit, *iterations)
	fmt.Fprintln(mainTable, "query\trows\tavg(ms)\tp50(ms)\tp95(ms)\tmax(ms)")
	for _, expr := range queries {
		durations, rows, err := measure(ctx, nodeRepo, scope, expr, *limit, *iterations)
		if err != nil {
			_ = mainTable.Flush()
			return fmt.Errorf("measure %q: %w", expr, err)
		}
		s := summarize(durations)
		fmt.Fprintf(mainTable, "%s\t%d\t%.2f\t%.2f\t%.2f\t%.2f\n", expr, rows, s.Avg, s.P50, s.P95, s.Max)
	}
	if err := mainTable.Flush(); err != nil {
		return err
	}
	fmt.Println()

	limitTable := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(limitTable, "First-page latency by limit (query vis:private, %d timed iterations after 1 discarded warm-up)\n", *iterations)
	fmt.Fprintln(limitTable, "limit\trows\tavg(ms)\tp50(ms)\tp95(ms)\tmax(ms)")
	for _, pageLimit := range []int{50, 100} {
		durations, rows, err := measure(ctx, nodeRepo, scope, "vis:private", pageLimit, *iterations)
		if err != nil {
			_ = limitTable.Flush()
			return fmt.Errorf("measure vis:private at limit %d: %w", pageLimit, err)
		}
		s := summarize(durations)
		fmt.Fprintf(limitTable, "%d\t%d\t%.2f\t%.2f\t%.2f\t%.2f\n", pageLimit, rows, s.Avg, s.P50, s.P95, s.Max)
	}
	if err := limitTable.Flush(); err != nil {
		return err
	}
	fmt.Println()

	p3Table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(p3Table, "P3 SearchPage / Stats / Facets / GroupNodes (%d timed iterations after 1 warm-up)\n", *iterations)
	fmt.Fprintln(p3Table, "operation\trows\tavg(ms)\tp50(ms)\tp95(ms)\tmax(ms)")
	p3Ops := []struct {
		label string
		fn    func() (int, error)
	}{
		{
			label: "SearchPage(sort=last_seen desc)",
			fn: func() (int, error) {
				res, err := nodeRepo.SearchPage(ctx, scope, store.NodeSearchInput{
					Query: "vis:private", Limit: *limit, Sort: store.NodeSortLastSeen, Dir: store.NodeSortDesc,
				})
				return len(res.Nodes), err
			},
		},
		{
			label: "SearchPage(sort=tier,sort2=latency)",
			fn: func() (int, error) {
				res, err := nodeRepo.SearchPage(ctx, scope, store.NodeSearchInput{
					Query: "vis:private", Limit: *limit, Sort: store.NodeSortTier, Dir: store.NodeSortAsc,
					Sort2: store.NodeSortLatency, Dir2: store.NodeSortAsc,
				})
				return len(res.Nodes), err
			},
		},
		{
			label: "SearchPage(groupBy=protocol:vless)",
			fn: func() (int, error) {
				res, err := nodeRepo.SearchPage(ctx, scope, store.NodeSearchInput{
					Query: "vis:private", Limit: *limit, GroupBy: store.NodeGroupProtocol, Group: "vless",
				})
				return len(res.Nodes), err
			},
		},
		{
			label: "Stats(vis:private)",
			fn: func() (int, error) {
				st, err := nodeRepo.Stats(ctx, scope, "vis:private")
				return int(st.Total), err
			},
		},
		{
			label: "Facets(vis:private)",
			fn: func() (int, error) {
				fc, err := nodeRepo.Facets(ctx, scope, "vis:private")
				return len(fc.Protocol), err
			},
		},
		{
			label: "GroupNodes(protocol)",
			fn: func() (int, error) {
				gr, err := nodeRepo.GroupNodes(ctx, scope, "vis:private", store.NodeGroupProtocol)
				return len(gr.Groups), err
			},
		},
	}
	for _, op := range p3Ops {
		durations, rows, err := measureFn(op.fn, *iterations)
		if err != nil {
			_ = p3Table.Flush()
			return fmt.Errorf("measure %s: %w", op.label, err)
		}
		s := summarize(durations)
		fmt.Fprintf(p3Table, "%s\t%d\t%.2f\t%.2f\t%.2f\t%.2f\n", op.label, rows, s.Avg, s.P50, s.P95, s.Max)
	}
	if err := p3Table.Flush(); err != nil {
		return err
	}

	if *exportRows > 0 {
		fmt.Println()
		scanned, scanDur, err := measureKeysetExportScan(ctx, nodeRepo, scope, *exportRows)
		if err != nil {
			return fmt.Errorf("export cursor scan: %w", err)
		}
		rate := 0.0
		if scanDur > 0 {
			rate = float64(scanned) / scanDur.Seconds()
		}
		fmt.Println("Export keyset scan (500-row pages)")
		fmt.Printf("  rows:        %d\n", scanned)
		fmt.Printf("  duration:    %.3f s\n", scanDur.Seconds())
		fmt.Printf("  throughput:  %.1f rows/s\n", rate)
	}
	return nil
}

// generateContentRange builds deterministic one-link-per-line share links for
// [startIndex, startIndex+count). Determinism keeps runs comparable; the
// tenant-scoped identity hash prevents collisions across runs.
func generateContentRange(startIndex, count int) (string, error) {
	var b strings.Builder
	b.Grow(count * 100)
	for i := 0; i < count; i++ {
		idx := startIndex + i
		id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("nodehub-perf/"+strconv.Itoa(idx)))
		fmt.Fprintf(&b, "vless://%s@h%d.example.com:443?security=tls&type=ws&path=%%2Fws#p%d\n", id, idx, idx)
	}
	content := b.String()
	if len(content) >= maxContentBytes {
		return "", fmt.Errorf("generated chunk (%d nodes) is %d bytes, at or above the %d byte cap; reduce -chunk-size", count, len(content), maxContentBytes)
	}
	return content, nil
}

// sameIDs reports whether two node ID lists contain the same set of IDs.
func sameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]struct{}, len(a))
	for _, id := range a {
		seen[id] = struct{}{}
	}
	for _, id := range b {
		if _, ok := seen[id]; !ok {
			return false
		}
	}
	return true
}

// measure returns the timed latencies and the page row count. The first call is
// an untimed warm-up so connection and plan setup do not skew the first sample.
func measure(ctx context.Context, repo *store.NodeRepository, scope store.TenantScope, expr string, limit, iterations int) ([]time.Duration, int, error) {
	return measureFn(func() (int, error) {
		page, _, err := repo.Search(ctx, scope, expr, limit, "")
		return len(page), err
	}, iterations)
}

func measureFn(fn func() (int, error), iterations int) ([]time.Duration, int, error) {
	rows, err := fn()
	if err != nil {
		return nil, 0, err
	}
	durations := make([]time.Duration, 0, iterations)
	for i := 0; i < iterations; i++ {
		start := time.Now()
		rows, err = fn()
		durations = append(durations, time.Since(start))
		if err != nil {
			return nil, 0, err
		}
	}
	return durations, rows, nil
}

func measureKeysetExportScan(ctx context.Context, repo *store.NodeRepository, scope store.TenantScope, targetRows int) (int, time.Duration, error) {
	start := time.Now()
	cursor := ""
	total := 0
	for total < targetRows {
		batch := 500
		if rem := targetRows - total; rem < batch {
			batch = rem
		}
		res, err := repo.SearchPage(ctx, scope, store.NodeSearchInput{
			Query: "vis:private", Limit: batch, Cursor: cursor,
		})
		if err != nil {
			return total, 0, err
		}
		if len(res.Nodes) == 0 {
			break
		}
		total += len(res.Nodes)
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return total, time.Since(start), nil
}

type latencySummary struct {
	Avg float64
	P50 float64
	P95 float64
	Max float64
}

func summarize(durations []time.Duration) latencySummary {
	if len(durations) == 0 {
		return latencySummary{}
	}
	sorted := append([]time.Duration(nil), durations...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var total time.Duration
	for _, d := range sorted {
		total += d
	}
	at := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(sorted)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		return float64(sorted[idx]) / float64(time.Millisecond)
	}
	return latencySummary{
		Avg: float64(total) / float64(len(sorted)) / float64(time.Millisecond),
		P50: at(0.50),
		P95: at(0.95),
		Max: float64(sorted[len(sorted)-1]) / float64(time.Millisecond),
	}
}

// dbHost returns host:port without user info or query parameters.
func dbHost(databaseURL string) string {
	u, err := url.Parse(databaseURL)
	if err != nil || u.Host == "" {
		return "<unknown>"
	}
	return u.Host
}

// redactSecret scrubs the full DSN and its password from error text.
func redactSecret(msg, databaseURL string) string {
	if databaseURL != "" {
		msg = strings.ReplaceAll(msg, databaseURL, "<database-url>")
	}
	if u, err := url.Parse(databaseURL); err == nil && u.User != nil {
		if password, ok := u.User.Password(); ok && password != "" {
			msg = strings.ReplaceAll(msg, password, "<redacted>")
		}
	}
	return msg
}
