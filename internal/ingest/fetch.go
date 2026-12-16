package ingest

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"haomesh/internal/model"
	"haomesh/internal/netguard"
	"haomesh/internal/tenancy"
)

const maxSourceBytes = 20 << 20

// manualRefreshCooldown prevents repeated manual refreshes from hammering one
// source. It is deliberately short: an administrator may need to retry after
// fixing a URL or credential.
const manualRefreshCooldown = 15 * time.Second

var (
	ErrSourceDisabled  = errors.New("source is disabled")
	ErrRefreshCooldown = errors.New("source refresh cooldown active")
)

// RefreshCooldownError reports how long the caller must wait before retrying a
// manual refresh.
type RefreshCooldownError struct {
	RetryAfter time.Duration
}

func (e *RefreshCooldownError) Error() string {
	return fmt.Sprintf("source refresh cooldown active; retry in %ds", int(e.RetryAfter.Seconds()+0.5))
}

func (e *RefreshCooldownError) Unwrap() error { return ErrRefreshCooldown }

func refreshCooldownRemaining(lastFetchAt *time.Time, now time.Time) time.Duration {
	if lastFetchAt == nil {
		return 0
	}
	elapsed := now.Sub(*lastFetchAt)
	if elapsed >= manualRefreshCooldown {
		return 0
	}
	return manualRefreshCooldown - elapsed
}

type fetchResult struct {
	Content       string
	ETag          string
	LastModified  string
	ContentType   string
	HTTPStatus    int
	NotModified   bool
	QuotaBytes    *int64
	UsedBytes     *int64
	UploadBytes   *int64
	DownloadBytes *int64
	ExpiresAt     *time.Time
}

// RefreshSource is the manual entry point used by the API. It keeps the
// 15s anti-hammering cooldown; use RefreshSourceWithTrigger for scheduler use.
func (s *Service) RefreshSource(ctx context.Context, scope tenancy.Scope, sourceID string) (Result, error) {
	return s.RefreshSourceWithTrigger(ctx, scope, sourceID, RefreshManual)
}

// RefreshSourceScheduled skips the manual debounce while keeping all fetch
// protections. The scheduler checks due time and soft pause before calling it.
func (s *Service) RefreshSourceScheduled(ctx context.Context, scope tenancy.Scope, sourceID string) (Result, error) {
	return s.RefreshSourceWithTrigger(ctx, scope, sourceID, RefreshScheduled)
}

// RefreshSourceWithTrigger fetches a subscription URL with conditional requests,
// SSRF protection and a response size cap, then runs the normal ingest pipeline.
// The trigger controls scheduling/debounce only; security checks are identical
// for manual and scheduled refreshes.
func (s *Service) RefreshSourceWithTrigger(ctx context.Context, scope tenancy.Scope, sourceID string, trigger RefreshTrigger) (Result, error) {
	source, err := s.repo.GetSource(ctx, scope, sourceID)
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(source.URL) == "" {
		return Result{}, fmt.Errorf("source has no URL")
	}
	if !source.Enabled || source.ArchivedAt != nil {
		return Result{}, ErrSourceDisabled
	}
	if trigger != RefreshScheduled {
		if remaining := refreshCooldownRemaining(source.LastFetchAt, time.Now()); remaining > 0 {
			return Result{}, &RefreshCooldownError{RetryAfter: remaining}
		}
	}

	fetched, err := s.fetchSource(ctx, source)
	now := time.Now().UTC()
	if err != nil {
		_, _ = s.repo.CreateSnapshot(ctx, scope, model.Snapshot{
			SourceID:    sourceID,
			Status:      "fetch_error",
			HTTPStatus:  fetched.HTTPStatus,
			ETag:        fetched.ETag,
			ContentType: fetched.ContentType,
			FetchedAt:   now,
		})
		_ = s.repo.UpdateFetchState(ctx, scope, sourceID, model.FetchState{
			FetchedAt:           now,
			Success:             false,
			LastError:           sanitizeDBText(err.Error()),
			ConsecutiveFailures: source.ConsecutiveFailures + 1,
			QuotaBytes:          fetched.QuotaBytes,
			UsedBytes:           fetched.UsedBytes,
			ExpiresAt:           fetched.ExpiresAt,
		})
		return Result{SourceID: sourceID}, err
	}
	if fetched.NotModified {
		_, _ = s.repo.CreateSnapshot(ctx, scope, model.Snapshot{
			SourceID:    sourceID,
			Status:      "not_modified",
			HTTPStatus:  fetched.HTTPStatus,
			ETag:        fetched.ETag,
			ContentType: fetched.ContentType,
			FetchedAt:   now,
		})
		_ = s.repo.UpdateFetchState(ctx, scope, sourceID, model.FetchState{
			FetchedAt:    now,
			Success:      true,
			ETag:         fetched.ETag,
			LastModified: fetched.LastModified,
			QuotaBytes:   fetched.QuotaBytes,
			UsedBytes:    fetched.UsedBytes,
			ExpiresAt:    fetched.ExpiresAt,
		})
		return Result{SourceID: sourceID, Format: "not-modified", NotModified: true}, nil
	}
	if strings.TrimSpace(fetched.Content) == "" {
		return Result{SourceID: sourceID}, fmt.Errorf("subscription returned empty content")
	}
	return s.importContent(ctx, scope, sourceID, fetched.Content, snapshotMeta{
		ETag:         fetched.ETag,
		LastModified: fetched.LastModified,
		ContentType:  fetched.ContentType,
		HTTPStatus:   fetched.HTTPStatus,
		QuotaBytes:   fetched.QuotaBytes,
		UsedBytes:    fetched.UsedBytes,
		ExpiresAt:    fetched.ExpiresAt,
		FetchedAt:    now,
	})
}

func (s *Service) fetchSource(ctx context.Context, source *model.Source) (fetchResult, error) {
	var result fetchResult
	u, err := url.Parse(source.URL)
	if err != nil {
		return result, fmt.Errorf("invalid source URL: %w", err)
	}
	if err := validateFetchURL(u, s.allowPrivate); err != nil {
		return result, err
	}

	userAgent := strings.TrimSpace(source.UserAgent)
	if userAgent == "" {
		userAgent = "HaoMesh/0.2"
	}
	headers := map[string]string{
		"User-Agent": userAgent,
		"Accept":     "*/*",
	}
	for key, value := range source.Headers {
		// User-Agent, conditional and transport headers are managed above and
		// by the HTTP client; API validation rejects them as custom headers.
		headers[key] = value
	}
	if source.ETag != "" {
		headers["If-None-Match"] = source.ETag
	}
	if source.LastModified != "" {
		headers["If-Modified-Since"] = source.LastModified
	}

	var resp *http.Response
	if source.ProxyNodeID != "" {
		if s.nodeFetcher == nil {
			return result, errors.New("proxy download is not configured")
		}
		if source.TenantID == "" {
			return result, errors.New("proxy download requires a tenant-scoped source")
		}
		resp, err = s.nodeFetcher.FetchViaNode(ctx, tenancy.Scope{TenantID: source.TenantID},
			source.ProxyNodeID, source.URL, headers, maxSourceBytes)
	} else {
		var req *http.Request
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, source.URL, nil)
		if err != nil {
			return result, err
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		resp, err = s.httpClient(source.InsecureTLS).Do(req)
	}
	if err != nil {
		return result, fmt.Errorf("fetch %s: %w", source.URL, err)
	}
	defer resp.Body.Close()

	result.HTTPStatus = resp.StatusCode
	// HTTP header values are byte strings that are not guaranteed to be valid
	// UTF-8. They are persisted in source_snapshots/sources text columns, so
	// sanitize at the DB boundary; the body itself stays raw so per-entry NUL
	// checks can still classify malformed names and servers.
	result.ETag = sanitizeDBText(resp.Header.Get("ETag"))
	result.LastModified = sanitizeDBText(resp.Header.Get("Last-Modified"))
	result.ContentType = sanitizeDBText(resp.Header.Get("Content-Type"))
	if source.ParseUsage {
		result.QuotaBytes, result.UsedBytes, result.UploadBytes, result.DownloadBytes, result.ExpiresAt = parseSubscriptionUserinfo(resp.Header.Get("Subscription-Userinfo"))
	}
	if resp.StatusCode == http.StatusNotModified {
		result.NotModified = true
		return result, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return result, fmt.Errorf("fetch %s: HTTP %d: %s", source.URL, resp.StatusCode, sanitizeDBText(strings.TrimSpace(string(body))))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return result, fmt.Errorf("read subscription: %w", err)
	}
	if len(body) > maxSourceBytes {
		return result, fmt.Errorf("subscription exceeds %d bytes", maxSourceBytes)
	}
	result.Content = string(body)
	return result, nil
}

func (s *Service) httpClient(insecureTLS bool) *http.Client {
	guard := netguard.New(netguard.Config{
		AllowPrivate: s.allowPrivate,
		Dialer:       &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second},
	})
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           guard.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	if insecureTLS {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402: explicit per-source opt-in
	}
	return &http.Client{
		Transport: transport,
		Timeout:   45 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return validateFetchURL(req.URL, s.allowPrivate)
		},
	}
}

func validateFetchURL(u *url.URL, allowPrivate bool) error {
	if u == nil {
		return errors.New("empty URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return errors.New("URL has no host")
	}
	guard := netguard.New(netguard.Config{AllowPrivate: allowPrivate})
	if err := guard.CheckHostname(host); err != nil {
		return fmt.Errorf("blocked host %q", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := guard.CheckIP(ip); err != nil {
			return fmt.Errorf("blocked private address %s", ip)
		}
	}
	return nil
}

func parseSubscriptionUserinfo(header string) (*int64, *int64, *int64, *int64, *time.Time) {
	var quota, used, upload, download *int64
	var expires *time.Time
	for _, part := range strings.Split(header, ";") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "total":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n > 0 {
				quota = &n
			}
		case "used":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 {
				used = &n
			}
		case "upload":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 {
				upload = &n
			}
		case "download":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 {
				download = &n
			}
		case "expire":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n > 0 {
				t := time.Unix(n, 0).UTC()
				expires = &t
			}
		}
	}
	if used == nil && (upload != nil || download != nil) {
		sum := int64(0)
		if upload != nil {
			sum += *upload
		}
		if download != nil {
			sum += *download
		}
		used = &sum
	}
	return quota, used, upload, download, expires
}
