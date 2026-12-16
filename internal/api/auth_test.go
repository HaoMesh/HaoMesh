package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nodehub/internal/auth"
)

func authTestHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

func authRequest(method, path, remote string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	if remote != "" {
		req.RemoteAddr = remote
	}
	return req
}

func TestSessionAuthRequiresSession(t *testing.T) {
	handler := withSessionAuth(nil, time.Hour, authTestHandler())

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authRequest(http.MethodGet, "/api/v1/nodes", "192.0.2.10:1234"))
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("unauthenticated status = %d, WWW-Authenticate = %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

func TestSessionAuthExemptPaths(t *testing.T) {
	handler := withSessionAuth(nil, time.Hour, authTestHandler())

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/healthz"},
		{http.MethodGet, "/readyz"},
		{http.MethodGet, "/metrics"},
		{http.MethodGet, "/api/v1/auth/status"},
		{http.MethodGet, "/api/v1/auth/captcha"},
		{http.MethodPost, "/api/v1/auth/login"},
		{http.MethodPost, "/api/v1/auth/setup"},
		{http.MethodGet, "/api/v1/share/token123"},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, authRequest(tc.method, tc.path, "192.0.2.10:1234"))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s %s status = %d, want 204", tc.method, tc.path, rec.Code)
		}
	}
}

func TestSessionAuthRejectsCrossOriginWrites(t *testing.T) {
	// The origin check runs before session resolution, so a foreign-origin write
	// is rejected as CSRF even without a cookie.
	handler := withSessionAuth(nil, time.Hour, authTestHandler())
	req := authRequest(http.MethodPost, "/api/v1/nodes", "192.0.2.10:1234")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		name   string
		origin string
		host   string
		fwd    string
		want   bool
	}{
		{"missing origin", "", "nodehub.local", "", true},
		{"same origin", "https://nodehub.local", "nodehub.local", "", true},
		{"case-insensitive host", "https://NodeHub.Local", "nodehub.local", "", true},
		{"different origin", "https://evil.example", "nodehub.local", "", false},
		{"malformed origin", "://", "nodehub.local", "", false},
		{"same port", "http://192.168.5.105:18080", "192.168.5.105:18080", "", true},
		{"different port", "http://192.168.5.105:9999", "192.168.5.105:18080", "", false},
		{"proxy stripped port", "http://192.168.5.105:18080", "192.168.5.105", "", true},
		{"forwarded host wins", "https://hub.example.com", "api:8080", "hub.example.com", true},
		{"forwarded host with port", "https://hub.example.com:8443", "api:8080", "hub.example.com:8443", true},
		{"forwarded host list", "https://hub.example.com", "api:8080", "hub.example.com, proxy.local", true},
		{"forwarded host mismatch", "https://evil.example", "api:8080", "hub.example.com", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes", nil)
			req.Host = tc.host
			if tc.fwd != "" {
				req.Header.Set("X-Forwarded-Host", tc.fwd)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := sameOrigin(req); got != tc.want {
				t.Fatalf("sameOrigin = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSessionAuthRejectsCrossOriginLogin(t *testing.T) {
	// Login and setup are unauthenticated POSTs but must still reject a foreign
	// Origin, otherwise an attacker page can sign the victim into an account it
	// controls (login CSRF).
	handler := withSessionAuth(nil, time.Hour, authTestHandler())
	for _, path := range []string{"/api/v1/auth/login", "/api/v1/auth/setup"} {
		req := authRequest(http.MethodPost, path, "192.0.2.10:1234")
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s cross-origin status = %d, want 403", path, rec.Code)
		}
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.Host = "nodehub.local"
	setSessionCookie(rec, req, "token", time.Hour)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != SessionCookieName || c.Value != "token" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookie: %+v", c)
	}
	if c.Secure {
		t.Fatal("plain HTTP cookie must not be Secure")
	}

	rec = httptest.NewRecorder()
	req.Header.Set("X-Forwarded-Proto", "https")
	setSessionCookie(rec, req, "token", time.Hour)
	if !rec.Result().Cookies()[0].Secure {
		t.Fatal("X-Forwarded-Proto=https cookie must be Secure")
	}
}

func TestAuthHelpers(t *testing.T) {
	if !isMutating(http.MethodDelete) || isMutating(http.MethodGet) {
		t.Fatal("isMutating misclassified a method")
	}
	if got := clientIP(&http.Request{RemoteAddr: "[::1]:5555"}); got != "::1" {
		t.Fatalf("clientIP = %q, want ::1", got)
	}
	if err := auth.ValidatePassword("long-enough-password", "a@b.co"); err != nil {
		t.Fatalf("validate password: %v", err)
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		name     string
		remote   string
		forward  string
		expected string
	}{
		{"direct public peer", "203.0.113.9:5555", "198.51.100.1", "203.0.113.9"},
		{"proxy forwards client", "172.18.0.3:5555", "198.51.100.7", "198.51.100.7"},
		{"rightmost hop wins", "127.0.0.1:5555", "1.2.3.4, 198.51.100.7", "198.51.100.7"},
		{"loopback without forward", "[::1]:5555", "", "::1"},
		{"garbage forward ignored", "127.0.0.1:5555", "not-an-ip", "127.0.0.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := &http.Request{RemoteAddr: tc.remote, Header: http.Header{}}
			if tc.forward != "" {
				req.Header.Set("X-Forwarded-For", tc.forward)
			}
			if got := clientIP(req); got != tc.expected {
				t.Fatalf("clientIP = %q, want %q", got, tc.expected)
			}
		})
	}
}
