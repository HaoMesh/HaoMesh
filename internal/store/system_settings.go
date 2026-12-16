package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"haomesh/internal/auth"
)

// totpAssociatedData binds the encrypted TOTP secret to this domain. Renaming
// it requires re-sealing the stored secret (see `haomesh-migrate -direction
// rekey`); otherwise TOTP verification fails to decrypt.
const totpAssociatedData = "haomesh/system/totp"

// SystemSettings stores single-instance branding, session lifetime, and 2FA state.
type SystemSettings struct {
	SiteName        string    `json:"siteName"`
	SiteIcon        string    `json:"siteIcon"`
	SessionTTLHours int       `json:"sessionTtlHours"`
	TOTPEnabled     bool      `json:"totpEnabled"`
	TOTPSecretEnc   string    `json:"-"`
	LoginKeyEnabled bool      `json:"loginKeyEnabled"`
	LoginKeyHash    string    `json:"-"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type SystemSettingsRepository struct {
	store *Store
}

func NewSystemSettingsRepository(store *Store) *SystemSettingsRepository {
	return &SystemSettingsRepository{store: store}
}

func defaultSystemSettings() SystemSettings {
	return SystemSettings{
		SiteName:        "HaoMesh",
		SessionTTLHours: 168,
	}
}

func (r *SystemSettingsRepository) Get(ctx context.Context) (SystemSettings, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return defaultSystemSettings(), nil
	}
	row := r.store.pool.QueryRow(ctx, `
		SELECT site_name, site_icon, session_ttl_hours, totp_enabled, totp_secret_enc, COALESCE(login_key_hash,''), updated_at
		FROM system_settings WHERE id = 1`)
	var s SystemSettings
	if err := row.Scan(&s.SiteName, &s.SiteIcon, &s.SessionTTLHours, &s.TOTPEnabled, &s.TOTPSecretEnc, &s.LoginKeyHash, &s.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return defaultSystemSettings(), nil
		}
		return defaultSystemSettings(), err
	}
	s.LoginKeyEnabled = s.LoginKeyHash != ""
	if s.SiteName == "" {
		s.SiteName = "HaoMesh"
	}
	if s.SessionTTLHours <= 0 {
		s.SessionTTLHours = 168
	}
	return s, nil
}

func (r *SystemSettingsRepository) UpsertBranding(ctx context.Context, siteName, siteIcon string, sessionTTLHours int) (SystemSettings, error) {
	if siteName == "" {
		siteName = "HaoMesh"
	}
	if sessionTTLHours <= 0 {
		sessionTTLHours = 168
	}
	if r == nil || r.store == nil || r.store.pool == nil {
		s := defaultSystemSettings()
		s.SiteName = siteName
		s.SiteIcon = siteIcon
		s.SessionTTLHours = sessionTTLHours
		return s, nil
	}
	row := r.store.pool.QueryRow(ctx, `
		INSERT INTO system_settings (id, site_name, site_icon, session_ttl_hours, updated_at)
		VALUES (1, $1, $2, $3, now())
		ON CONFLICT (id) DO UPDATE SET
		  site_name = EXCLUDED.site_name,
		  site_icon = EXCLUDED.site_icon,
		  session_ttl_hours = EXCLUDED.session_ttl_hours,
		  updated_at = now()
		RETURNING site_name, site_icon, session_ttl_hours, totp_enabled, totp_secret_enc, COALESCE(login_key_hash,''), updated_at`,
		siteName, siteIcon, sessionTTLHours)
	var s SystemSettings
	if err := row.Scan(&s.SiteName, &s.SiteIcon, &s.SessionTTLHours, &s.TOTPEnabled, &s.TOTPSecretEnc, &s.LoginKeyHash, &s.UpdatedAt); err != nil {
		return SystemSettings{}, err
	}
	s.LoginKeyEnabled = s.LoginKeyHash != ""
	return s, nil
}

type totpSecretPayload struct {
	V int    `json:"v"`
	N string `json:"n"`
	C string `json:"c"`
}

func (r *SystemSettingsRepository) SetTOTP(ctx context.Context, enabled bool, plainSecret string) error {
	if r == nil || r.store == nil || r.store.pool == nil {
		return errors.New("system settings store not configured")
	}
	enc := ""
	if enabled {
		if plainSecret == "" {
			return errors.New("empty totp secret")
		}
		box := r.store.secretBoxOrNil()
		if box == nil {
			return errors.New("secret box not configured")
		}
		ct, nonce, kv, err := box.Seal([]byte(plainSecret), []byte(totpAssociatedData))
		if err != nil {
			return err
		}
		payload := totpSecretPayload{
			V: kv,
			N: base64.StdEncoding.EncodeToString(nonce),
			C: base64.StdEncoding.EncodeToString(ct),
		}
		buf, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		enc = string(buf)
	}
	_, err := r.store.pool.Exec(ctx, `
		INSERT INTO system_settings (id, totp_enabled, totp_secret_enc, updated_at)
		VALUES (1, $1, $2, now())
		ON CONFLICT (id) DO UPDATE SET
		  totp_enabled = EXCLUDED.totp_enabled,
		  totp_secret_enc = EXCLUDED.totp_secret_enc,
		  totp_last_step = 0,
		  updated_at = now()`, enabled, enc)
	return err
}

// VerifyTOTPCode verifies a 6-digit code and atomically records the matched
// time-step. A code for a step at or before the last consumed step is rejected,
// so a captured code cannot be replayed during its ±30s window (including
// across multiple API instances, because the step lives in PostgreSQL).
func (r *SystemSettingsRepository) VerifyTOTPCode(ctx context.Context, code string) (bool, error) {
	if r == nil || r.store == nil || r.store.pool == nil {
		return false, nil
	}
	tx, err := r.store.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin totp verify: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var (
		enabled  bool
		enc      string
		lastStep int64
	)
	err = tx.QueryRow(ctx, `
		SELECT totp_enabled, totp_secret_enc, COALESCE(totp_last_step, 0)
		FROM system_settings WHERE id = 1 FOR UPDATE`).Scan(&enabled, &enc, &lastStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load totp settings: %w", err)
	}
	if !enabled || enc == "" {
		return false, nil
	}
	var payload totpSecretPayload
	if err := json.Unmarshal([]byte(enc), &payload); err != nil {
		return false, fmt.Errorf("decode totp payload: %w", err)
	}
	nonce, err := base64.StdEncoding.DecodeString(payload.N)
	if err != nil {
		return false, fmt.Errorf("decode totp nonce: %w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(payload.C)
	if err != nil {
		return false, fmt.Errorf("decode totp ciphertext: %w", err)
	}
	box := r.store.secretBoxOrNil()
	if box == nil {
		return false, errors.New("secret box not configured")
	}
	plain, err := box.Open(ct, nonce, []byte(totpAssociatedData), payload.V)
	if err != nil {
		return false, fmt.Errorf("open totp secret: %w", err)
	}
	step, ok := auth.VerifyTOTPStep(string(plain), code, time.Now())
	if !ok || step <= lastStep {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE system_settings SET totp_last_step = $1, updated_at = now() WHERE id = 1`, step); err != nil {
		return false, fmt.Errorf("persist totp step: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit totp verify: %w", err)
	}
	return true, nil
}

// SetLoginKeyHash stores or clears the PBKDF2-hashed admin login secret key.
func (r *SystemSettingsRepository) SetLoginKeyHash(ctx context.Context, hash string) error {
	if r == nil || r.store == nil || r.store.pool == nil {
		return errors.New("system settings store not configured")
	}
	_, err := r.store.pool.Exec(ctx, `
		INSERT INTO system_settings (id, login_key_hash, updated_at)
		VALUES (1, $1, now())
		ON CONFLICT (id) DO UPDATE SET
		  login_key_hash = EXCLUDED.login_key_hash,
		  updated_at = now()`, hash)
	return err
}

// VerifyLoginKey verifies a raw secret key against the configured login_key_hash.
func (r *SystemSettingsRepository) VerifyLoginKey(ctx context.Context, rawKey string) bool {
	if r == nil || r.store == nil || r.store.pool == nil || rawKey == "" {
		return false
	}
	settings, err := r.Get(ctx)
	if err != nil || settings.LoginKeyHash == "" {
		return false
	}
	return auth.VerifyPassword(settings.LoginKeyHash, rawKey)
}
