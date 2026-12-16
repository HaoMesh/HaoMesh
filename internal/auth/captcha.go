package auth

import (
	"image/color"
	"strings"
	"time"

	"github.com/mojocn/base64Captcha"
)

// CaptchaChallenge is returned to unauthenticated sign-in clients.
type CaptchaChallenge struct {
	ID    string `json:"captchaId"`
	Image string `json:"image"`
}

// CaptchaService generates and verifies one-time alphanumeric CAPTCHA images.
type CaptchaService struct {
	store  base64Captcha.Store
	driver *base64Captcha.DriverString
}

// NewCaptchaService builds a memory-backed alphanumeric CAPTCHA service with a 5-minute TTL.
func NewCaptchaService() *CaptchaService {
	store := base64Captcha.NewMemoryStore(2048, 5*time.Minute)
	driver := base64Captcha.NewDriverString(
		46,
		136,
		4,
		base64Captcha.OptionShowHollowLine|base64Captcha.OptionShowSlimeLine,
		4,
		"23456789ABCDEFGHJKLMNPQRSTUVWXYZ",
		&color.RGBA{R: 248, G: 250, B: 252, A: 255},
		nil,
		nil,
	)
	return &CaptchaService{store: store, driver: driver}
}

// Generate creates a fresh CAPTCHA image challenge.
func (s *CaptchaService) Generate() (CaptchaChallenge, error) {
	id, b64s, _, err := base64Captcha.NewCaptcha(s.driver, s.store).Generate()
	if err != nil {
		return CaptchaChallenge{}, err
	}
	return CaptchaChallenge{ID: id, Image: b64s}, nil
}

// Verify checks the challenge answer case-insensitively and always consumes it (one-time use).
func (s *CaptchaService) Verify(id, answer string) bool {
	id = strings.TrimSpace(id)
	answer = strings.TrimSpace(answer)
	if id == "" || answer == "" {
		return false
	}
	return s.store.Verify(id, strings.ToUpper(answer), true)
}

// PeekAnswerForTest reads the expected challenge answer without consuming it.
func (s *CaptchaService) PeekAnswerForTest(id string) string {
	return s.store.Get(id, false)
}
