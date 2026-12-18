package embedded

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"haomesh/internal/domain"
)

// startConnectProxy is a tiny HTTP CONNECT proxy used to prove the embedded
// dialer really carries traffic through the parsed proxy node.
func startConnectProxy(t *testing.T) (string, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		upstream, err := net.DialTimeout("tcp", r.Host, 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			upstream.Close()
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		client, buf, err := hj.Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		_, _ = client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
		go func() {
			defer upstream.Close()
			defer client.Close()
			_, _ = io.Copy(upstream, buf)
		}()
		go func() {
			defer upstream.Close()
			defer client.Close()
			_, _ = io.Copy(client, upstream)
		}()
	}))
	return srv.Listener.Addr().String(), srv.Close
}

func TestDialerFetchesThroughEmbeddedProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok-from-target")
	}))
	defer target.Close()

	proxyAddr, closeProxy := startConnectProxy(t)
	defer closeProxy()
	host, portText, _ := net.SplitHostPort(proxyAddr)
	var port int
	for _, ch := range portText {
		port = port*10 + int(ch-'0')
	}

	dialer, err := New(&domain.Node{Protocol: "http", Server: host, Port: port}, "probe-test")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer dialer.Close()

	client := &http.Client{Transport: &http.Transport{
		DialContext:       dialer.DialContext,
		DisableKeepAlives: true,
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET through embedded dialer: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(bufio.NewReader(resp.Body))
	if string(body) != "ok-from-target" {
		t.Fatalf("body = %q", string(body))
	}
}

func TestNewRejectsUnknownProtocol(t *testing.T) {
	if _, err := New(&domain.Node{Protocol: "no-such-proto", Server: "127.0.0.1", Port: 9}, "x"); err == nil {
		t.Fatal("want error for unsupported protocol")
	}
	if _, err := New(nil, "x"); err == nil {
		t.Fatal("want error for nil node")
	}
}
