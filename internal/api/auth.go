package api

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"haomesh/internal/auth"
	"haomesh/internal/model"
	"haomesh/internal/store"
	"haomesh/internal/tenancy"
)

// SessionCookieName is the HttpOnly cookie carrying the opaque login token.
const SessionCookieName = "haomesh_session"

// sessionTouchInterval bounds how often an active session writes last_seen_at.
const sessionTouchInterval = time.Hour

// apiTokenTouchInterval bounds how often an API token writes last_used_at.
const apiTokenTouchInterval = 5 * time.Minute

type principalKey struct{}

// principalFrom returns the authenticated caller attached by withSessionAuth.
func principalFrom(ctx context.Context) (model.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(model.Principal)
	return p, ok
}

// withSessionAuth delegates to withAuth with no API token store (used by unit
// tests and callers without external token support).
func withSessionAuth(sessions *store.SessionRepository, ttl time.Duration, next http.Handler) http.Handler {
	return withAuth(sessions, nil, ttl, next)
}

// withAuth authenticates requests via either an external API bearer token
// (`Authorization: Bearer <token>` or `X-API-Key`) or the browser session cookie.
func withAuth(sessions *store.SessionRepository, apiTokens *store.APITokenRepository, ttl time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer := extractAPIToken(r)
		// Cookie-authenticated browser writes must pass same-origin CSRF checks.
		// Explicit Bearer / X-API-Key callers do not rely on ambient cookies, so
		// cross-origin agent tools may call mutating endpoints without CSRF origin rejection.
		if bearer == "" && isMutating(r.Method) && !sameOrigin(r) {
			writeAPIError(w, r, http.StatusForbidden, "csrf_origin", "cross-origin request rejected")
			return
		}

		if bearer != "" {
			principal, ok := resolveAPIToken(r, bearer, apiTokens)
			if !ok {
				w.Header().Set("WWW-Authenticate", `Bearer realm="haomesh"`)
				writeAPIError(w, r, http.StatusUnauthorized, "invalid_token", "invalid, expired, or revoked API token")
				return
			}
			if isSessionOnlyPath(r.URL.Path) {
				writeAPIError(w, r, http.StatusForbidden, "token_management_forbidden", "API tokens cannot manage sessions or API tokens")
				return
			}
			if required := requiredScopeForRequest(r.Method, r.URL.Path); required != "" && !auth.HasAPIScope(principal.Scopes, required) {
				writeInsufficientScopeError(w, r, required)
				return
			}
			if apiTokens != nil {
				_ = apiTokens.Touch(r.Context(), principal.APITokenID, time.Now().UTC(), apiTokenTouchInterval)
			}
			ctx := context.WithValue(r.Context(), principalKey{}, principal)
			ctx = context.WithValue(ctx, tenantScopeKey{}, tenancy.Scope{TenantID: principal.Tenant.ID})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// Resolve the session even for exempt paths: /auth/status must report the
		// signed-in user, and a signed-in visitor of a public share keeps their
		// tenant scope. Exempt paths just tolerate a missing session.
		principal, ok := resolveSession(r, sessions)
		if !ok {
			if authExemptPath(r.URL.Path, r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", `Session realm="haomesh"`)
			writeAPIError(w, r, http.StatusUnauthorized, "unauthenticated", "sign-in required")
			return
		}
		principal.AuthMethod = "session"
		if !sessionRoleAllowsWrite(r, principal.Role) {
			writeRoleForbidden(w, r)
			return
		}
		if sessions != nil {
			// A failed touch must not fail the request; the session was already
			// validated.
			_ = sessions.Touch(r.Context(), principal.SessionID, time.Now().UTC(), sessionTouchInterval)
		}
		ctx := context.WithValue(r.Context(), principalKey{}, principal)
		ctx = context.WithValue(ctx, tenantScopeKey{}, tenancy.Scope{TenantID: principal.Tenant.ID})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func extractAPIToken(r *http.Request) string {
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); authz != "" {
		if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
			return strings.TrimSpace(authz[7:])
		}
	}
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		return key
	}
	return ""
}

func resolveAPIToken(r *http.Request, token string, apiTokens *store.APITokenRepository) (model.Principal, bool) {
	if apiTokens == nil || token == "" {
		return model.Principal{}, false
	}
	principal, err := apiTokens.PrincipalByTokenHash(r.Context(), auth.HashSessionToken(token))
	if err != nil {
		return model.Principal{}, false
	}
	return principal, true
}

// resolveSession reads the cookie and loads the principal. Any lookup failure
// is treated as "not signed in" so expired or revoked sessions get a clean 401.
func resolveSession(r *http.Request, sessions *store.SessionRepository) (model.Principal, bool) {
	if sessions == nil {
		return model.Principal{}, false
	}
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return model.Principal{}, false
	}
	principal, err := sessions.PrincipalByTokenHash(r.Context(), auth.HashSessionToken(cookie.Value))
	if err != nil {
		return model.Principal{}, false
	}
	return principal, true
}

// authExemptPath reports whether path needs no session.
func authExemptPath(path, method string) bool {
	switch path {
	case "/healthz", "/readyz", "/metrics":
		return true
	case "/api/v1/auth/status", "/api/v1/auth/captcha":
		return method == http.MethodGet
	case "/api/v1/auth/setup", "/api/v1/auth/login", "/api/v1/auth/login-key":
		return method == http.MethodPost
	}
	return isPublicSharePath(path)
}

// publicPath reports paths that must also bypass tenant resolution.
func publicPath(path string) bool {
	switch path {
	case "/healthz", "/readyz", "/metrics":
		return true
	case "/api/v1/auth/status", "/api/v1/auth/captcha", "/api/v1/auth/setup", "/api/v1/auth/login", "/api/v1/auth/login-key":
		return true
	}
	return isPublicSharePath(path)
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// sameOrigin compares the Origin (or Referer) host with the host this request
// was addressed to. A missing Origin is allowed: non-browser clients do not
// send one, and they cannot be tricked into attaching the victim's cookie.
//
// The authoritative host is X-Forwarded-Host when a reverse proxy sets it
// (nginx forwards $http_host so the external port survives), else Host. When
// both sides carry an explicit port the ports must match too, which stops a
// page served from another port on the same host from driving writes; when the
// proxy has already stripped the port, only the hostnames can be compared.
func sameOrigin(r *http.Request) bool {
	source := strings.TrimSpace(r.Header.Get("Origin"))
	if source == "" {
		source = strings.TrimSpace(r.Header.Get("Referer"))
	}
	if source == "" {
		return true
	}
	parsed, err := url.Parse(source)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if i := strings.IndexByte(host, ','); i >= 0 {
		host = strings.TrimSpace(host[:i])
	}
	if host == "" {
		host = r.Host
	}
	if !strings.EqualFold(parsed.Hostname(), stripPort(host)) {
		return false
	}
	originPort, hostPort := parsed.Port(), portOf(host)
	if originPort != "" && hostPort != "" {
		return originPort == hostPort
	}
	return true
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return strings.Trim(host, "[]")
}

func portOf(host string) string {
	if _, port, err := net.SplitHostPort(host); err == nil {
		return port
	}
	return ""
}

// clientIP returns the request's source address for throttling. When the
// direct peer is a private or loopback address (our reverse proxy), the
// rightmost X-Forwarded-For entry is used instead: nginx appends the real peer
// last, so a client-supplied prefix cannot spoof it, and every user behind the
// proxy would otherwise share one throttle key. A direct public peer keeps its
// own address and any X-Forwarded-For it sends is ignored.
func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil || !(ip.IsLoopback() || ip.IsPrivate()) {
		return host
	}
	forwarded := r.Header.Get("X-Forwarded-For")
	if i := strings.LastIndexByte(forwarded, ','); i >= 0 {
		forwarded = forwarded[i+1:]
	}
	forwarded = strings.TrimSpace(forwarded)
	if candidate := net.ParseIP(forwarded); candidate != nil {
		return candidate.String()
	}
	return host
}

// secureCookie reports whether the session cookie should carry Secure. It is
// true for direct TLS and for reverse-proxy requests that advertise HTTPS via
// X-Forwarded-Proto.
func secureCookie(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// setSessionCookie writes the session cookie. MaxAge mirrors the server-side
// expiry so browsers drop the cookie at the same time.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl.Seconds()),
	})
}

// clearSessionCookie expires the cookie immediately.
func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
