package store

import (
	"context"
	"errors"
	"fmt"
	"haomesh/internal/model"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"haomesh/internal/secret"
)

var ErrNotFound = model.ErrNotFound

// Store owns the PostgreSQL connection pool. Repositories take a tenant scope
// explicitly; no repository method may run without one for tenant-owned data.
type Store struct {
	pool      *pgxpool.Pool
	secretBox atomic.Pointer[secret.Box]

	// identityKey is the tenant identity master key used to recompute a node's
	// identity hash when an operator edits identity-relevant fields. It is set
	// once during process startup.
	identityKey []byte

	targetsMu    sync.RWMutex
	targetsCache map[string]detectionTargetCacheEntry
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 10
	// Keep a few warm connections so the first request after a menu switch does
	// not pay a fresh TCP/auth round trip; health checks replace sockets that
	// this Windows host's loopback filter tears down.
	cfg.MinConns = 4
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 10 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Store{pool: pool}, nil
}

// WarmPool establishes n connections before the process starts serving. The
// CLI API calls it so the first page load after a restart does not pay several
// TCP/auth round trips; tests and short-lived tools can skip it.
func (s *Store) WarmPool(ctx context.Context, n int) error {
	if s == nil || s.pool == nil {
		return errors.New("store is not initialized")
	}
	if n <= 0 {
		return nil
	}
	held := make([]*pgxpool.Conn, 0, n)
	for i := 0; i < n; i++ {
		conn, err := s.pool.Acquire(ctx)
		if err != nil {
			for _, c := range held {
				c.Release()
			}
			return fmt.Errorf("warm database pool: %w", err)
		}
		held = append(held, conn)
	}
	for _, c := range held {
		c.Release()
	}
	return nil
}

func (s *Store) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}

// SetSecretBox enables envelope encryption for secrets that live in tables
// owned by the store (currently custom pool inbound passwords). Call it once
// during process startup before serving requests. A nil box disables sealing;
// reads of already-sealed values then fail closed.
func (s *Store) SetSecretBox(box *secret.Box) {
	if s == nil {
		return
	}
	s.secretBox.Store(box)
}

// SetIdentityKey enables identity recomputation for node edits. Call it once
// during process startup before serving requests.
func (s *Store) SetIdentityKey(key []byte) {
	if s == nil {
		return
	}
	s.identityKey = append([]byte(nil), key...)
}

func (s *Store) identityKeyOrNil() []byte {
	if s == nil {
		return nil
	}
	return s.identityKey
}

func (s *Store) secretBoxOrNil() *secret.Box {
	if s == nil {
		return nil
	}
	return s.secretBox.Load()
}

func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("store is not initialized")
	}
	return s.pool.Ping(ctx)
}
