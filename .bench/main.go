package main

import (
	"context"
	"fmt"

	"haomesh/internal/auth"
	"haomesh/internal/config"
	"haomesh/internal/store"
)

func main() {
	ctx := context.Background()
	cfg, _ := config.Load()
	db, _ := store.Open(ctx, cfg.DatabaseURL)
	defer db.Close()
	var userID string
	if err := db.Pool().QueryRow(ctx, `select id::text from users limit 1`).Scan(&userID); err != nil {
		fmt.Println("ERR", err)
		return
	}
	token, prefix, hash, _ := auth.NewAPIToken()
	_, err := db.Pool().Exec(ctx,
		`INSERT INTO api_tokens (id, tenant_id, user_id, name, token_prefix, token_hash, scopes, expires_at)
		 VALUES (gen_random_uuid(), $1, $2, 'bench', $3, $4,
		 '{shares:read,shares:write,routing:read,routing:write,hosts:read,hosts:write}', now() + interval '1 hour')`,
		cfg.DefaultTenantID, userID, prefix, hash)
	if err != nil {
		fmt.Println("ERR", err)
		return
	}
	fmt.Println(token)
}
