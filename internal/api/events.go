package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// inspectionEvent is a lightweight change notification. Clients use it to
// refresh the inspection job list, running strip, selected detail and schedule
// list; the payload deliberately carries no inspection results or credentials.
type inspectionEvent struct {
	Type       string    `json:"type"`
	JobID      string    `json:"jobId,omitempty"`
	ScheduleID string    `json:"scheduleId,omitempty"`
	ItemID     int64     `json:"itemId,omitempty"`
	Status     string    `json:"status,omitempty"`
	At         time.Time `json:"at"`
}

// eventHub fans out inspection change events per tenant. Subscribers are
// best-effort: a slow client drops events rather than blocking the queue.
type eventHub struct {
	mu   sync.Mutex
	subs map[string]map[chan []byte]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{subs: make(map[string]map[chan []byte]struct{})}
}

func (h *eventHub) subscribe(tenantID string) (<-chan []byte, func()) {
	ch := make(chan []byte, 16)
	h.mu.Lock()
	if h.subs[tenantID] == nil {
		h.subs[tenantID] = make(map[chan []byte]struct{})
	}
	h.subs[tenantID][ch] = struct{}{}
	h.mu.Unlock()

	unsubscribe := func() {
		h.mu.Lock()
		if set := h.subs[tenantID]; set != nil {
			delete(set, ch)
			if len(set) == 0 {
				delete(h.subs, tenantID)
			}
		}
		h.mu.Unlock()
	}
	return ch, unsubscribe
}

func (h *eventHub) publish(tenantID string, event inspectionEvent) {
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	data, err := json.Marshal(event)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[tenantID] {
		select {
		case ch <- data:
		default:
			// The client is not keeping up; it will refresh from polling.
		}
	}
}

var inspectionEvents = newEventHub()

func publishInspectionEvent(tenantID string, event inspectionEvent) {
	inspectionEvents.publish(tenantID, event)
}

// handleInspectionEvents streams inspection changes over Server-Sent Events.
// The stream is tenant-scoped and keeps the HTTP write deadline open; clients
// that cannot keep a stream open continue to poll the existing endpoints.
func (s *Server) handleInspectionEvents(w http.ResponseWriter, r *http.Request) {
	scope, ok := tenantScopeFrom(r.Context())
	if !ok {
		writeAPIError(w, r, http.StatusUnauthorized, "tenant_required", "tenant context missing")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, r, http.StatusInternalServerError, "stream_unsupported", "streaming is not supported")
		return
	}
	// The server's WriteTimeout would otherwise terminate a healthy stream.
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return
	}
	flusher.Flush()

	ch, unsubscribe := inspectionEvents.subscribe(scope.TenantID)
	defer unsubscribe()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-ch:
			if _, err := fmt.Fprintf(w, "event: inspection\ndata: %s\n\n", data); err != nil {
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
