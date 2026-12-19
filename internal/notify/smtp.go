package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Mailer sends plain-text notification email (member invitations). It is
// disabled unless both a host and a from-address are configured, so a
// deployment without SMTP simply skips invitations instead of failing them.
type Mailer struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	Timeout  time.Duration
	// TLSMode is "starttls" (default), "tls" or "none".
	TLSMode string
	// InsecureSkipVerify disables certificate verification (lab setups only).
	InsecureSkipVerify bool
}

// NewMailer builds a mailer from configuration; an empty host disables it.
func NewMailer(host string, port int, username, password, from, tlsMode string, insecure bool, timeout time.Duration) *Mailer {
	if port == 0 {
		port = 587
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	mode := strings.ToLower(strings.TrimSpace(tlsMode))
	if mode == "" {
		mode = "starttls"
	}
	return &Mailer{
		Host: strings.TrimSpace(host), Port: port,
		Username: username, Password: password, From: strings.TrimSpace(from),
		Timeout: timeout, TLSMode: mode, InsecureSkipVerify: insecure,
	}
}

// Enabled reports whether the mailer has enough configuration to send.
func (m *Mailer) Enabled() bool {
	return m != nil && strings.TrimSpace(m.Host) != "" && strings.TrimSpace(m.From) != ""
}

// Send delivers one plain-text message. Headers are sanitized so a crafted
// recipient cannot inject extra headers.
func (m *Mailer) Send(ctx context.Context, to, subject, body string) error {
	if !m.Enabled() {
		return errors.New("mailer is not configured")
	}
	to = sanitizeHeader(to)
	subject = sanitizeHeader(subject)
	if to == "" || !strings.Contains(to, "@") {
		return fmt.Errorf("invalid recipient %q", to)
	}
	message := strings.Join([]string{
		"From: " + m.From,
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Date: " + time.Now().UTC().Format(time.RFC1123Z),
		"",
		body,
	}, "\r\n")

	address := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	dialer := &net.Dialer{Timeout: m.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(m.Timeout))
	}

	var client *smtp.Client
	if m.TLSMode == "tls" {
		tlsConn := tls.Client(conn, m.tlsConfig())
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("smtp tls: %w", err)
		}
		client, err = smtp.NewClient(tlsConn, m.Host)
	} else {
		client, err = smtp.NewClient(conn, m.Host)
	}
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer func() { _ = client.Close() }()

	if m.TLSMode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(m.tlsConfig()); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}
	if m.Username != "" {
		auth := smtp.PlainAuth("", m.Username, m.Password, m.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(m.From); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("smtp rcpt: %w", err)
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := writer.Write([]byte(message)); err != nil {
		_ = writer.Close()
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	return client.Quit()
}

func (m *Mailer) tlsConfig() *tls.Config {
	return &tls.Config{ServerName: m.Host, InsecureSkipVerify: m.InsecureSkipVerify, MinVersion: tls.VersionTLS12}
}

// sanitizeHeader strips CR/LF so user-supplied values cannot inject headers.
func sanitizeHeader(value string) string {
	value = strings.ReplaceAll(value, "\r", "")
	value = strings.ReplaceAll(value, "\n", "")
	return strings.TrimSpace(value)
}
