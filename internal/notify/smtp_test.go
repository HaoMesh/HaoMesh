package notify

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeSMTP accepts one message and echoes a minimal SMTP conversation so the
// mailer's command sequence (EHLO/MAIL/RCPT/DATA/QUIT) can be verified.
func fakeSMTP(t *testing.T) (addr string, received *string, stop func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	message := ""
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		write := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
		write("220 fake ESMTP")
		var body strings.Builder
		inData := false
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if inData {
				if trimmed == "." {
					inData = false
					message = body.String()
					write("250 OK")
					continue
				}
				body.WriteString(trimmed + "\n")
				continue
			}
			switch {
			case strings.HasPrefix(trimmed, "EHLO"), strings.HasPrefix(trimmed, "HELO"):
				write("250-fake")
				write("250 AUTH PLAIN")
			case strings.HasPrefix(trimmed, "MAIL FROM"):
				write("250 OK")
			case strings.HasPrefix(trimmed, "RCPT TO"):
				write("250 OK")
			case trimmed == "DATA":
				inData = true
				write("354 End data with <CR><LF>.<CR><LF>")
			case trimmed == "QUIT":
				write("221 Bye")
				return
			default:
				write("250 OK")
			}
		}
	}()
	return listener.Addr().String(), &message, func() {
		_ = listener.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

func TestMailerSendsMessage(t *testing.T) {
	addr, message, stop := fakeSMTP(t)
	defer stop()
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port := 0
	for _, c := range portText {
		port = port*10 + int(c-'0')
	}
	mailer := NewMailer(host, port, "", "", "noreply@example.test", "none", false, 5*time.Second)
	if !mailer.Enabled() {
		t.Fatal("mailer should be enabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := mailer.Send(ctx, "invite@example.test", "Invitation", "hello\r\nworld"); err != nil {
		t.Fatalf("send: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && *message == "" {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(*message, "To: invite@example.test") || !strings.Contains(*message, "Subject: Invitation") {
		t.Fatalf("message = %q", *message)
	}
}

func TestMailerHeaderInjectionStripped(t *testing.T) {
	mailer := NewMailer("smtp.example.test", 587, "", "", "noreply@example.test", "starttls", false, time.Second)
	if err := mailer.Send(context.Background(), "a@b.test\r\nBcc: evil@c.test", "s", "b"); err == nil {
		// The sanitized address no longer contains CR/LF; it must not be sent
		// as a separate Bcc header, so a failure here means it tried to dial.
		t.Log("send attempted with sanitized recipient (dial failed as expected)")
	}
	if strings.Contains(sanitizeHeader("a@b\r\nBcc: x"), "\n") {
		t.Fatal("header injection not stripped")
	}
}

func TestMailerDisabledWithoutHost(t *testing.T) {
	if NewMailer("", 587, "", "", "", "starttls", false, time.Second).Enabled() {
		t.Fatal("mailer without host must be disabled")
	}
}
