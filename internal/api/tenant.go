package api

import (
	"context"
	"net/http"
	"strings"

	"haomesh/internal/tenancy"
)

type tenantScopeKey struct{}

// withTenant attaches the tenant scope resolved by withSessionAuth. The tenant
// comes from the signed-in principal, never from a request header, so a client
// cannot switch tenants by changing a header.
func withTenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := tenantScopeFrom(r.Context()); ok {
			next.ServeHTTP(w, r)
			return
		}
		if publicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		// Authenticated routes reach this point only through withSessionAuth,
		// which sets the scope. Missing scope means the middleware chain is
		// misconfigured; fail closed instead of guessing a tenant.
		writeAPIError(w, r, http.StatusInternalServerError, "tenant_unavailable", "tenant context missing")
	})
}

func tenantScopeFrom(ctx context.Context) (tenancy.Scope, bool) {
	scope, ok := ctx.Value(tenantScopeKey{}).(tenancy.Scope)
	return scope, ok
}

// isPublicSharePath reports whether path is exactly the tokenized public share
// route. The token is the capability; the share's stored tenant scopes queries.
func isPublicSharePath(path string) bool {
	const prefix = "/api/v1/share/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	rest := strings.TrimPrefix(path, prefix)
	return rest != "" && !strings.Contains(rest, "/")
}
