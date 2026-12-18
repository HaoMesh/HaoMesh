// Package notify publishes config-driven outbound events. Delivery is
// best-effort: no configuration means no network activity, and delivery
// failures are logged but never change the caller's control flow.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Event names are part of the webhook contract; operators subscribe to them
// through WEBHOOK_EVENTS.
const (
	EventGatewayError         = "gateway.error"
	EventGatewayQuotaExceeded = "gateway.quota_exceeded"
	EventGatewayActive        = "gateway.active"
	EventSourceRefreshFailed  = "source.refresh_failed"
	EventShareDeviceBlocked   = "share.device_blocked"
	EventNodeBulkDeleted      = "node.bulk_deleted"

	SignatureHeader = "X-HaoMesh-Signature"
)

const (
	defaultTimeout = 5 * time.Second
	retryAttempts  = 2 // initial send plus exactly one retry
	retryDelay     = 100 * time.Millisecond
	maxSummaryLen  = 512
	maxIDLen       = 256
)

// Config is populated from WEBHOOK_* environment variables. Empty URLs or
// Events disable the notifier entirely.
type Config struct {
	URLs    []string
	Secret  string
	Timeout time.Duration
	Events  []string
	// Optional Telegram channel. When both fields are set the notifier also
	// posts a short text message to the configured chat.
	TelegramBotToken string
	TelegramChatID   string
	// TelegramAPIBase overrides https://api.telegram.org (tests only).
	TelegramAPIBase string
}

// Enabled reports whether any delivery can happen.
func (c Config) Enabled() bool {
	if len(c.Events) == 0 {
		return false
	}
	return len(c.URLs) > 0 || c.telegramEnabled()
}

func (c Config) telegramEnabled() bool {
	return strings.TrimSpace(c.TelegramBotToken) != "" && strings.TrimSpace(c.TelegramChatID) != ""
}

func (c Config) subscribes(event string) bool {
	for _, e := range c.Events {
		if e == "*" || e == event {
			return true
		}
	}
	return false
}

// Payload is deliberately small: event metadata and a sanitized summary only.
// No tokens, credentials or raw configuration ever enter this structure.
type Payload struct {
	Event      string `json:"event"`
	Time       string `json:"time"`
	ResourceID string `json:"resource_id,omitempty"`
	Summary    string `json:"summary,omitempty"`
}

// Notifier is safe for concurrent use. Publish returns without waiting for
// network I/O; Close drains in-flight deliveries during shutdown.
type Notifier struct {
	cfg    Config
	client *http.Client
	logger *slog.Logger
	wg     sync.WaitGroup
}

// New builds a notifier. A disabled configuration yields a no-op notifier that
// performs no network I/O.
func New(cfg Config, logger *slog.Logger) *Notifier {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &Notifier{
		cfg:    cfg,
		client: &http.Client{Timeout: cfg.Timeout},
		logger: logger,
	}
}

// Publish enqueues an event asynchronously. The caller's cancellation does not
// abort delivery; each HTTP attempt has its own bounded timeout.
func (n *Notifier) Publish(ctx context.Context, event, resourceID, summary string) {
	if !n.cfg.Enabled() || !n.cfg.subscribes(event) {
		return
	}
	payload := Payload{
		Event:      event,
		Time:       time.Now().UTC().Format(time.RFC3339Nano),
		ResourceID: truncate(resourceID, maxIDLen),
		Summary:    sanitizeSummary(summary),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		n.logger.Warn("webhook payload encode failed", "event", event, "error", err)
		return
	}
	base := context.WithoutCancel(ctx)
	n.wg.Add(1)
	go func() {
		defer n.wg.Done()
		for _, target := range n.cfg.URLs {
			if n.deliver(base, target, body) {
				continue
			}
			n.logger.Warn("webhook delivery failed", "event", event)
		}
		if n.cfg.telegramEnabled() {
			text := "HaoMesh: " + event
			if payload.ResourceID != "" {
				text += " (" + payload.ResourceID + ")"
			}
			if payload.Summary != "" {
				text += " — " + payload.Summary
			}
			if !n.deliverTelegram(base, text) {
				n.logger.Warn("telegram delivery failed", "event", event)
			}
		}
	}()
}

// Close waits for in-flight deliveries so shutdown does not drop them abruptly.
func (n *Notifier) Close() {
	n.wg.Wait()
}

func (n *Notifier) deliver(ctx context.Context, target string, body []byte) bool {
	for attempt := 1; attempt <= retryAttempts; attempt++ {
		if n.postOnce(ctx, target, body) {
			return true
		}
		if attempt < retryAttempts {
			timer := time.NewTimer(retryDelay)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return false
			case <-timer.C:
			}
		}
	}
	return false
}

func (n *Notifier) postOnce(ctx context.Context, target string, body []byte) bool {
	attemptCtx, cancel := context.WithTimeout(ctx, n.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		n.logger.Warn("webhook request build failed", "error", err)
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	if n.cfg.Secret != "" {
		req.Header.Set(SignatureHeader, "sha256="+sign(body, n.cfg.Secret))
	}
	resp, err := n.client.Do(req)
	if err != nil {
		n.logger.Warn("webhook request failed", "error", err)
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		n.logger.Warn("webhook rejected delivery", "status", resp.StatusCode)
		return false
	}
	return true
}

func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		return s[:max]
	}
	return s
}

var (
	sensitiveKV = regexp.MustCompile(`(?i)((?:token|secret|password|passwd|authorization|bearer|api[_-]?key|credential)\s*[=:]\s*)([^\s,;]+)`)
	bearerValue = regexp.MustCompile(`(?i)(bearer\s+)([A-Za-z0-9._~+/=-]+)`)
	urlQuery    = regexp.MustCompile(`(?i)(https?://[^\s?]+)\?[^\s]*`)
	urlUserinfo = regexp.MustCompile(`(?i)(https?://)[^/@\s]+@`)
)

func sanitizeSummary(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s)
	s = urlQuery.ReplaceAllString(s, "$1")
	s = urlUserinfo.ReplaceAllString(s, "$1[REDACTED]@")
	s = sensitiveKV.ReplaceAllString(s, "${1}[REDACTED]")
	s = bearerValue.ReplaceAllString(s, "${1}[REDACTED]")
	return truncate(s, maxSummaryLen)
}

func (n *Notifier) deliverTelegram(ctx context.Context, text string) bool {
	base := strings.TrimRight(strings.TrimSpace(n.cfg.TelegramAPIBase), "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	endpoint := base + "/bot" + n.cfg.TelegramBotToken + "/sendMessage"
	payload, err := json.Marshal(map[string]any{
		"chat_id":                  n.cfg.TelegramChatID,
		"text":                     truncate(text, maxSummaryLen),
		"disable_web_page_preview": true,
	})
	if err != nil {
		return false
	}
	for attempt := 1; attempt <= retryAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return false
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := n.client.Do(req)
		if err != nil {
			if attempt < retryAttempts {
				select {
				case <-ctx.Done():
					return false
				case <-time.After(retryDelay):
					continue
				}
			}
			return false
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return true
		}
		if attempt < retryAttempts {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(retryDelay):
			}
		}
	}
	return false
}
