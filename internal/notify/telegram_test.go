package notify

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTelegramDelivery(t *testing.T) {
	received := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.HasSuffix(r.URL.Path, "/sendMessage") {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		received <- string(body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	n := New(Config{
		Events: []string{"*"}, Timeout: 2 * time.Second,
		TelegramBotToken: "123:token", TelegramChatID: "42", TelegramAPIBase: srv.URL,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	n.Publish(context.Background(), EventGatewayActive, "pool-1", "gateway started")
	n.Close()
	select {
	case body := <-received:
		var payload map[string]any
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatal(err)
		}
		if payload["chat_id"] != "42" || !strings.Contains(payload["text"].(string), "gateway.active") {
			t.Fatalf("payload = %v", payload)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no telegram request received")
	}
}
