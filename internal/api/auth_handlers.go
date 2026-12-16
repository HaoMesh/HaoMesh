package api

import (
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"haomesh/internal/auth"
	"haomesh/internal/model"
	"haomesh/internal/store"
)

// authUserView is the safe public projection of an account.
type authUserView struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"displayName"`
	LastLoginAt *time.Time `json:"lastLoginAt,omitempty"`
}

type authTenantView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type authStatusResponse struct {
	NeedsSetup      bool            `json:"needsSetup"`
	Authenticated   bool            `json:"authenticated"`
	AuthMethod      string          `json:"authMethod,omitempty"`
	APITokenID      string          `json:"apiTokenId,omitempty"`
	Scopes          []string        `json:"scopes,omitempty"`
	User            *authUserView   `json:"user,omitempty"`
	Tenant          *authTenantView `json:"tenant,omitempty"`
	Role            string          `json:"role,omitempty"`
	SiteName        string          `json:"siteName"`
	SiteIcon        string          `json:"siteIcon,omitempty"`
	TOTPEnabled     bool            `json:"totpEnabled"`
	LoginKeyEnabled bool            `json:"loginKeyEnabled"`
}

func userView(u model.User) authUserView {
	return authUserView{ID: u.ID, Email: u.Email, DisplayName: u.DisplayName, LastLoginAt: u.LastLoginAt}
}

func tenantView(t model.Tenant) authTenantView {
	return authTenantView{ID: t.ID, Name: t.Name, Slug: t.Slug}
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	needsSetup := false
	if s.users != nil {
		exists, err := s.users.AnyExists(r.Context())
		if err != nil {
			s.logger.Error("check setup state", "error", err)
			writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not read setup state")
			return
		}
		needsSetup = !exists
	}
	resp := authStatusResponse{
		NeedsSetup: needsSetup,
		SiteName:   "HaoMesh",
	}
	if s.systemSettings != nil {
		if sys, err := s.systemSettings.Get(r.Context()); err == nil {
			if sys.SiteName != "" {
				resp.SiteName = sys.SiteName
			}
			resp.SiteIcon = sys.SiteIcon
			resp.TOTPEnabled = sys.TOTPEnabled
			resp.LoginKeyEnabled = sys.LoginKeyEnabled
		}
	}
	if principal, ok := principalFrom(r.Context()); ok {
		view := userView(principal.User)
		tenant := tenantView(principal.Tenant)
		resp.Authenticated = true
		resp.AuthMethod = principal.AuthMethod
		resp.APITokenID = principal.APITokenID
		resp.Scopes = principal.Scopes
		resp.User = &view
		resp.Tenant = &tenant
		resp.Role = principal.Role
	}
	writeJSON(w, http.StatusOK, resp)
}

type setupRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var req setupRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	email, err := normalizeEmail(req.Email)
	if err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_email", "a valid email address is required")
		return
	}
	if err := auth.ValidatePassword(req.Password, email); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_password", err.Error())
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.logger.Error("hash password", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not create account")
		return
	}
	displayName := strings.TrimSpace(req.DisplayName)
	user, err := s.users.CreateFirst(r.Context(), s.cfg.DefaultTenantID, email, displayName, hash)
	if errors.Is(err, model.ErrSetupComplete) {
		writeAPIError(w, r, http.StatusConflict, "setup_complete", "an account already exists; sign in instead")
		return
	}
	if err != nil {
		s.logger.Error("create first admin", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not create account")
		return
	}
	s.logger.Info("first administrator created", "email", user.Email, "tenant_id", s.cfg.DefaultTenantID, "request_id", requestIDFrom(r.Context()))

	tenant, err := s.tenants.Get(r.Context(), store.TenantScope{TenantID: s.cfg.DefaultTenantID})
	if err != nil {
		s.logger.Error("load tenant after setup", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not load tenant")
		return
	}
	s.startSession(w, r, user, *tenant, "owner")
}

func (s *Server) handleAuthCaptcha(w http.ResponseWriter, r *http.Request) {
	if s.captcha == nil {
		writeAPIError(w, r, http.StatusServiceUnavailable, "captcha_unavailable", "captcha service unavailable")
		return
	}
	challenge, err := s.captcha.Generate()
	if err != nil {
		s.logger.Error("generate captcha", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not generate verification code")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, challenge)
}

type loginRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	TOTPCode    string `json:"totpCode,omitempty"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	key := clientIP(r) + "|" + email
	// The CAPTCHA is a separate, cheaper throttle: a mistyped image code must
	// not consume the credential budget, otherwise a couple of typos lock the
	// account out even when the password is correct.
	captchaKey := "captcha|" + clientIP(r)
	if ok, retry := s.captchaLimiter.Allow(captchaKey); !ok {
		w.Header().Set("Retry-After", retryAfterSeconds(retry))
		writeAPIError(w, r, http.StatusTooManyRequests, "too_many_attempts", "too many verification code attempts; try again later")
		return
	}
	if s.captcha == nil || !s.captcha.Verify(req.CaptchaID, req.CaptchaCode) {
		s.captchaLimiter.Fail(captchaKey)
		writeAPIError(w, r, http.StatusBadRequest, "invalid_captcha", "invalid or expired verification code")
		return
	}
	if ok, retry := s.loginLimiter.Allow(key); !ok {
		w.Header().Set("Retry-After", retryAfterSeconds(retry))
		writeAPIError(w, r, http.StatusTooManyRequests, "too_many_attempts", "too many failed sign-in attempts; try again later")
		return
	}
	if email == "" || req.Password == "" {
		s.loginLimiter.Fail(key)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	user, err := s.users.ByEmail(r.Context(), email)
	if err != nil {
		// Burn an equivalent PBKDF2 check so response time does not reveal
		// whether the account exists.
		auth.BurnPasswordCheck(req.Password)
		s.loginLimiter.Fail(key)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	if user.Status != "active" || !auth.VerifyPassword(user.PasswordHash, req.Password) {
		s.loginLimiter.Fail(key)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	if s.systemSettings != nil {
		if sys, err := s.systemSettings.Get(r.Context()); err == nil && sys.TOTPEnabled {
			if strings.TrimSpace(req.TOTPCode) == "" {
				writeAPIError(w, r, http.StatusUnauthorized, "totp_required", "two-factor authentication code is required")
				return
			}
			validTOTP, err := s.systemSettings.VerifyTOTPCode(r.Context(), req.TOTPCode)
			if err != nil || !validTOTP {
				s.loginLimiter.Fail(key)
				writeAPIError(w, r, http.StatusUnauthorized, "invalid_totp", "invalid two-factor authentication code")
				return
			}
		}
	}
	tenant, role, err := s.users.PrimaryTenant(r.Context(), user.ID)
	if err != nil {
		s.logger.Warn("login without tenant membership", "user_id", user.ID, "error", err)
		s.loginLimiter.Fail(key)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	s.loginLimiter.Reset(key)
	if err := s.users.SetLastLogin(r.Context(), user.ID, time.Now().UTC()); err != nil {
		s.logger.Warn("record last login", "user_id", user.ID, "error", err)
	}
	s.logger.Info("login succeeded", "user_id", user.ID, "email", user.Email, "request_id", requestIDFrom(r.Context()))
	s.startSession(w, r, user, tenant, role)
}

type loginKeyRequest struct {
	SecretKey   string `json:"secretKey"`
	TOTPCode    string `json:"totpCode,omitempty"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
}

func (s *Server) handleAuthLoginKey(w http.ResponseWriter, r *http.Request) {
	var req loginKeyRequest
	if err := readJSON(w, r, &req); err != nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_body", "invalid JSON body")
		return
	}
	key := "login-key|" + clientIP(r)
	captchaKey := "captcha|" + clientIP(r)
	if ok, retry := s.captchaLimiter.Allow(captchaKey); !ok {
		w.Header().Set("Retry-After", retryAfterSeconds(retry))
		writeAPIError(w, r, http.StatusTooManyRequests, "too_many_attempts", "too many verification code attempts; try again later")
		return
	}
	if s.captcha == nil || !s.captcha.Verify(req.CaptchaID, req.CaptchaCode) {
		s.captchaLimiter.Fail(captchaKey)
		writeAPIError(w, r, http.StatusBadRequest, "invalid_captcha", "invalid or expired verification code")
		return
	}
	if ok, retry := s.loginLimiter.Allow(key); !ok {
		w.Header().Set("Retry-After", retryAfterSeconds(retry))
		writeAPIError(w, r, http.StatusTooManyRequests, "too_many_attempts", "too many failed sign-in attempts; try again later")
		return
	}
	rawSecret := strings.TrimSpace(req.SecretKey)
	if rawSecret == "" || s.systemSettings == nil || !s.systemSettings.VerifyLoginKey(r.Context(), rawSecret) {
		auth.BurnPasswordCheck(rawSecret)
		s.loginLimiter.Fail(key)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid access key")
		return
	}
	if sys, err := s.systemSettings.Get(r.Context()); err == nil && sys.TOTPEnabled {
		if strings.TrimSpace(req.TOTPCode) == "" {
			writeAPIError(w, r, http.StatusUnauthorized, "totp_required", "two-factor authentication code is required")
			return
		}
		validTOTP, err := s.systemSettings.VerifyTOTPCode(r.Context(), req.TOTPCode)
		if err != nil || !validTOTP {
			s.loginLimiter.Fail(key)
			writeAPIError(w, r, http.StatusUnauthorized, "invalid_totp", "invalid two-factor authentication code")
			return
		}
	}
	user, err := s.users.FirstActiveOwner(r.Context())
	if err != nil {
		s.loginLimiter.Fail(key)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_credentials", "no active administrator account configured")
		return
	}
	tenant, role, err := s.users.PrimaryTenant(r.Context(), user.ID)
	if err != nil {
		s.loginLimiter.Fail(key)
		writeAPIError(w, r, http.StatusUnauthorized, "invalid_credentials", "account membership missing")
		return
	}
	s.loginLimiter.Reset(key)
	if err := s.users.SetLastLogin(r.Context(), user.ID, time.Now().UTC()); err != nil {
		s.logger.Warn("record last login", "user_id", user.ID, "error", err)
	}
	s.logger.Info("login via secret key succeeded", "user_id", user.ID, "request_id", requestIDFrom(r.Context()))
	s.startSession(w, r, user, tenant, role)
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthenticated", "sign-in required")
		return
	}
	if err := s.sessions.Revoke(r.Context(), principal.SessionID); err != nil {
		s.logger.Error("revoke session", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not sign out")
		return
	}
	clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// startSession creates a session row and sets the cookie, then returns the
// authenticated status payload.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, user model.User, tenant model.Tenant, role string) {
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		s.logger.Error("generate session token", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not start session")
		return
	}
	now := time.Now().UTC()
	ttl := s.cfg.AuthSessionTTL
	if s.systemSettings != nil {
		if sys, err := s.systemSettings.Get(r.Context()); err == nil && sys.SessionTTLHours > 0 {
			ttl = time.Duration(sys.SessionTTLHours) * time.Hour
		}
	}
	if ttl <= 0 {
		ttl = auth.DefaultSessionTTL
	}
	session := model.Session{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		TenantID:  tenant.ID,
		TokenHash: hash,
		UserAgent: truncateUserAgent(r.UserAgent()),
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
	}
	if err := s.sessions.Create(r.Context(), session); err != nil {
		s.logger.Error("create session", "error", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "could not start session")
		return
	}
	setSessionCookie(w, r, token, ttl)
	view := userView(user)
	tenantOut := tenantView(tenant)
	siteName := "HaoMesh"
	siteIcon := ""
	totpEnabled := false
	loginKeyEnabled := false
	if s.systemSettings != nil {
		if sys, err := s.systemSettings.Get(r.Context()); err == nil {
			if sys.SiteName != "" {
				siteName = sys.SiteName
			}
			siteIcon = sys.SiteIcon
			totpEnabled = sys.TOTPEnabled
			loginKeyEnabled = sys.LoginKeyEnabled
		}
	}
	writeJSON(w, http.StatusOK, authStatusResponse{
		NeedsSetup:      false,
		Authenticated:   true,
		User:            &view,
		Tenant:          &tenantOut,
		Role:            role,
		SiteName:        siteName,
		SiteIcon:        siteIcon,
		TOTPEnabled:     totpEnabled,
		LoginKeyEnabled: loginKeyEnabled,
	})
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", errors.New("email is required")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", errors.New("invalid email")
	}
	return email, nil
}

func truncateUserAgent(ua string) string {
	ua = strings.TrimSpace(ua)
	if len(ua) > 300 {
		return ua[:300]
	}
	return ua
}

func retryAfterSeconds(d time.Duration) string {
	seconds := int(d.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	return strconv.Itoa(seconds)
}
