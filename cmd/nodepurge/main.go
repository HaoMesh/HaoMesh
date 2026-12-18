// Command nodepurge deletes the nodes whose connectivity inspection in one
// job came back completely unreachable. It prints the candidate count by
// default; pass -apply to actually delete (the deletion is snapshotted into
// node_deletion_audit).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"haomesh/internal/config"
	"haomesh/internal/store"
)

func main() {
	jobID := flag.String("job", "", "inspection job id whose unreachable nodes are purged")
	apply := flag.Bool("apply", false, "actually delete; without it only counts candidates")
	tenantID := flag.String("tenant", "", "tenant id (defaults to DEFAULT_TENANT_ID)")
	flag.Parse()
	if *jobID == "" {
		fmt.Fprintln(os.Stderr, "-job is required")
		os.Exit(2)
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}
	tenant := *tenantID
	if tenant == "" {
		tenant = cfg.DefaultTenantID
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()
	scope := store.TenantScope{TenantID: tenant}
	repo := store.NewInspectionRepository(st)
	if !*apply {
		count, err := repo.CountUnreachableFromJob(ctx, scope, *jobID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "count: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("dry-run: %d nodes would be deleted (pass -apply to delete)\n", count)
		return
	}
	deleted, err := repo.PurgeUnreachableFromJob(ctx, scope, *jobID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "purge: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("deleted %d unreachable nodes\n", deleted)
}
