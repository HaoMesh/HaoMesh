package store

import (
	"context"
	"errors"
	"fmt"

	"nodehub/internal/model"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// NodeInput/SightingInput/IngestErrorInput/IngestResult are neutral DTOs (see internal/model).
type NodeInput = model.NodeInput
type SightingInput = model.SightingInput
type IngestErrorInput = model.IngestErrorInput
type IngestResult = model.IngestResult

type IngestRepository struct {
	store *Store
}

func NewIngestRepository(s *Store) *IngestRepository {
	return &IngestRepository{store: s}
}

const ingestBatchSize = 500

// Apply writes nodes, sightings and per-entry errors in one transaction.
// Node identity is tenant-scoped; re-importing a source updates last_seen only.
func (r *IngestRepository) Apply(
	ctx context.Context,
	scope TenantScope,
	sourceID, snapshotID string,
	nodes []NodeInput,
	sightings []SightingInput,
	ingestErrors []IngestErrorInput,
) (IngestResult, error) {
	var result IngestResult
	if err := scope.Validate(); err != nil {
		return result, err
	}
	if _, err := uuid.Parse(sourceID); err != nil {
		return result, fmt.Errorf("invalid source id: %w", err)
	}
	if _, err := uuid.Parse(snapshotID); err != nil {
		return result, fmt.Errorf("invalid snapshot id: %w", err)
	}

	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sourceCategory := SourceCategoryUnclassified
	if err := tx.QueryRow(ctx,
		`SELECT category FROM sources WHERE tenant_id = $1 AND id = $2`,
		scope.TenantID, sourceID).Scan(&sourceCategory); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return result, fmt.Errorf("load source category: %w", err)
	}

	// A new node's list key is derived from its own entry, so the INSERT can
	// write sort_name and source_category directly instead of forcing the
	// post-upsert maintenance statements to rewrite every fresh row. Multi-source
	// nodes still get their final key and category below.
	sightingNames := make([]string, len(nodes))
	for _, s := range sightings {
		if s.NodeIndex >= 0 && s.NodeIndex < len(sightingNames) {
			sightingNames[s.NodeIndex] = s.Name
		}
	}

	nodeIDs := make([]string, len(nodes))
	var insertedNodes int64
	for start := 0; start < len(nodes); start += ingestBatchSize {
		end := min(start+ingestBatchSize, len(nodes))
		batch := &pgx.Batch{}
		for i := start; i < end; i++ {
			n := nodes[i]
			batch.Queue(`
				INSERT INTO nodes
				 (id, tenant_id, identity_hash, protocol, server, port, transport, security, mux, extra,
				  display_name, sort_name, source_category, visibility, trust_class, tier, score, enabled, first_seen_at, last_seen_at, tier_changed_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11,left(COALESCE(NULLIF($14,''), NULLIF($11,''), ''), 200),$15,$12,$13,'probation',0,true,now(),now(),now())
				ON CONFLICT (tenant_id, identity_hash) DO UPDATE SET
				  last_seen_at = now(),
				  updated_at = now(),
				  visibility = CASE WHEN nodes.visibility='private' OR EXCLUDED.visibility='private' THEN 'private' ELSE 'public' END,
				  trust_class = GREATEST(nodes.trust_class, EXCLUDED.trust_class),
				  display_name = CASE WHEN nodes.display_name = '' THEN EXCLUDED.display_name ELSE nodes.display_name END
				RETURNING id, (xmax = 0)`,
				n.ID, scope.TenantID, n.IdentityHash, n.Protocol, n.Server, n.Port,
				jsonOrDefault(n.TransportJSON), jsonOrDefault(n.SecurityJSON), jsonOrDefault(n.MuxJSON), jsonOrDefault(n.ExtraJSON),
				n.DisplayName, n.Visibility, n.TrustClass, sightingNames[i], sourceCategory)
		}
		if err := runBatch(ctx, tx, batch, func(br pgx.BatchResults, _ int) error {
			for i := start; i < end; i++ {
				var inserted bool
				if err := br.QueryRow().Scan(&nodeIDs[i], &inserted); err != nil {
					return err
				}
				if inserted {
					insertedNodes++
				}
			}
			return nil
		}); err != nil {
			return result, fmt.Errorf("upsert nodes: %w", err)
		}
	}

	// Credentials are sealed by the ingest service before they reach the
	// store. The batch runs in the same transaction as the node upserts so a
	// node never becomes visible without its envelope.
	hasSecrets := false
	for i := range nodes {
		if len(nodes[i].SecretCiphertext) > 0 {
			hasSecrets = true
			break
		}
	}
	if hasSecrets {
		for start := 0; start < len(nodes); start += ingestBatchSize {
			end := min(start+ingestBatchSize, len(nodes))
			batch := &pgx.Batch{}
			count := 0
			for i := start; i < end; i++ {
				n := nodes[i]
				if len(n.SecretCiphertext) == 0 {
					continue
				}
				if len(n.SecretNonce) == 0 {
					return result, fmt.Errorf("upsert node secrets: node %d has no nonce", i)
				}
				if n.SecretKeyVersion <= 0 {
					return result, fmt.Errorf("upsert node secrets: node %d has invalid key version %d", i, n.SecretKeyVersion)
				}
				if n.CredentialFingerprint == "" {
					return result, fmt.Errorf("upsert node secrets: node %d has no credential fingerprint", i)
				}
				batch.Queue(`
					INSERT INTO node_secrets
					 (id, tenant_id, node_id, ciphertext, nonce, key_version, credential_fingerprint)
					VALUES ($1,$2,$3,$4,$5,$6,$7)
					ON CONFLICT (tenant_id, node_id) DO UPDATE SET
					  ciphertext = EXCLUDED.ciphertext,
					  nonce = EXCLUDED.nonce,
					  key_version = EXCLUDED.key_version,
					  credential_fingerprint = EXCLUDED.credential_fingerprint,
					  rotated_at = CASE
					    WHEN node_secrets.credential_fingerprint IS DISTINCT FROM EXCLUDED.credential_fingerprint
					      OR node_secrets.key_version IS DISTINCT FROM EXCLUDED.key_version
					    THEN now()
					    ELSE node_secrets.rotated_at
					  END`,
					uuid.NewString(), scope.TenantID, nodeIDs[i], n.SecretCiphertext, n.SecretNonce,
					n.SecretKeyVersion, n.CredentialFingerprint)
				count++
			}
			if count == 0 {
				continue
			}
			if err := runBatch(ctx, tx, batch, func(br pgx.BatchResults, n int) error {
				for i := 0; i < n; i++ {
					if _, err := br.Exec(); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return result, fmt.Errorf("upsert node secrets: %w", err)
			}
		}
	}

	for start := 0; start < len(sightings); start += ingestBatchSize {
		end := min(start+ingestBatchSize, len(sightings))
		batch := &pgx.Batch{}
		count := 0
		for i := start; i < end; i++ {
			s := sightings[i]
			if s.NodeIndex < 0 || s.NodeIndex >= len(nodeIDs) || nodeIDs[s.NodeIndex] == "" {
				continue
			}
			batch.Queue(`
				INSERT INTO sightings
				 (tenant_id, source_id, node_id, snapshot_id, name_in_source, raw_entry, trust_class, visibility, active, first_seen_at, last_seen_at)
				VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,true,now(),now())
				ON CONFLICT (tenant_id, source_id, node_id) DO UPDATE SET
				  snapshot_id = EXCLUDED.snapshot_id,
				  name_in_source = EXCLUDED.name_in_source,
				  raw_entry = EXCLUDED.raw_entry,
				  trust_class = EXCLUDED.trust_class,
				  visibility = EXCLUDED.visibility,
				  active = true,
				  last_seen_at = now()`,
				scope.TenantID, sourceID, nodeIDs[s.NodeIndex], snapshotID, s.Name, nullableJSON(s.RawEntry), s.TrustClass, s.Visibility)
			count++
		}
		if count == 0 {
			continue
		}
		if err := runBatch(ctx, tx, batch, func(br pgx.BatchResults, n int) error {
			for i := 0; i < n; i++ {
				if _, err := br.Exec(); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return result, fmt.Errorf("upsert sightings: %w", err)
		}
	}

	// A source that no longer delivers an entry marks its old sighting inactive.
	deactTag, err := tx.Exec(ctx,
		`UPDATE sightings SET active=false
		 WHERE tenant_id=$1 AND source_id=$2 AND (snapshot_id IS DISTINCT FROM $3)`,
		scope.TenantID, sourceID, snapshotID)
	if err != nil {
		return result, fmt.Errorf("deactivate stale sightings: %w", err)
	}

	sortNamesUpdated := insertedNodes
	// When every node in this import is brand new and zero sightings were
	// deactivated, INSERT INTO nodes already wrote exact sort_name and
	// source_category. Otherwise recompute across all touched sightings.
	if insertedNodes < int64(len(nodes)) || deactTag.RowsAffected() > 0 {
		sortUpdated, err := recomputeSourceSortNamesTx(ctx, tx, scope.TenantID, sourceID)
		if err != nil {
			return result, fmt.Errorf("recompute node sort names: %w", err)
		}
		sortNamesUpdated += sortUpdated

		if err := recomputeSourceNodeCategoriesTx(ctx, tx, scope.TenantID, sourceID); err != nil {
			return result, err
		}
	}

	for start := 0; start < len(ingestErrors); start += ingestBatchSize {
		end := min(start+ingestBatchSize, len(ingestErrors))
		batch := &pgx.Batch{}
		for i := start; i < end; i++ {
			e := ingestErrors[i]
			batch.Queue(`
				INSERT INTO ingest_errors (tenant_id, source_id, snapshot_id, raw_entry, error_code, error_message)
				VALUES ($1,$2,$3,$4,$5,$6)`,
				scope.TenantID, sourceID, snapshotID, e.RawEntry, e.ErrorCode, e.ErrorMessage)
		}
		if err := runBatch(ctx, tx, batch, func(br pgx.BatchResults, n int) error {
			for i := 0; i < n; i++ {
				if _, err := br.Exec(); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return result, fmt.Errorf("insert ingest errors: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return result, err
	}
	result.Nodes = len(nodes)
	result.Sightings = len(sightings)
	result.Errors = len(ingestErrors)
	result.NodeIDs = nodeIDs
	result.SortNamesUpdated = sortNamesUpdated
	return result, nil
}

func runBatch(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, consume func(pgx.BatchResults, int) error) error {
	br := tx.SendBatch(ctx, batch)
	if err := consume(br, batch.Len()); err != nil {
		_ = br.Close()
		return err
	}
	return br.Close()
}

func jsonOrDefault(s string) string {
	if s == "" {
		return "{}"
	}
	return s
}

func nullableJSON(s string) any {
	if s == "" {
		return nil
	}
	return s
}
