package metrics

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type requestKey struct {
	method string
	status string
}

type observation struct {
	count   uint64
	buckets []uint64
	sum     float64
}

// Registry is a dependency-free Prometheus text exposition registry for the
// control-plane process. It deliberately keeps label cardinality bounded to
// method and status; request paths are not used as labels.
type Registry struct {
	version  string
	started  time.Time
	mu       sync.Mutex
	requests map[requestKey]*observation
	inFlight int64
}

func New(version string) *Registry {
	return &Registry{
		version:  version,
		started:  time.Now(),
		requests: make(map[requestKey]*observation),
	}
}

func (r *Registry) IncInFlight() {
	r.mu.Lock()
	r.inFlight++
	r.mu.Unlock()
}

func (r *Registry) DecInFlight() {
	r.mu.Lock()
	if r.inFlight > 0 {
		r.inFlight--
	}
	r.mu.Unlock()
}

func (r *Registry) Observe(method string, status int, duration time.Duration) {
	key := requestKey{method: method, status: strconv.Itoa(status)}
	seconds := duration.Seconds()
	r.mu.Lock()
	defer r.mu.Unlock()
	obs := r.requests[key]
	if obs == nil {
		obs = &observation{buckets: make([]uint64, len(durationBuckets))}
		r.requests[key] = obs
	}
	obs.count++
	obs.sum += seconds
	for i, bound := range durationBuckets {
		if seconds <= bound {
			obs.buckets[i]++
		}
	}
}

func (r *Registry) Write(w http.ResponseWriter, extra map[string]float64) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	r.mu.Lock()
	requests := make(map[requestKey]observation, len(r.requests))
	for key, obs := range r.requests {
		copied := *obs
		copied.buckets = append([]uint64(nil), obs.buckets...)
		requests[key] = copied
	}
	inFlight := r.inFlight
	r.mu.Unlock()

	var b strings.Builder
	fmt.Fprintf(&b, "# HELP haomesh_build_info Build information for the HaoMesh control plane.\n")
	fmt.Fprintf(&b, "# TYPE haomesh_build_info gauge\n")
	fmt.Fprintf(&b, "haomesh_build_info{version=%q} 1\n", r.version)
	fmt.Fprintf(&b, "# HELP haomesh_uptime_seconds Process uptime in seconds.\n")
	fmt.Fprintf(&b, "# TYPE haomesh_uptime_seconds gauge\n")
	fmt.Fprintf(&b, "haomesh_uptime_seconds %s\n", formatFloat(time.Since(r.started).Seconds()))
	fmt.Fprintf(&b, "# HELP haomesh_http_in_flight Current in-flight HTTP requests.\n")
	fmt.Fprintf(&b, "# TYPE haomesh_http_in_flight gauge\n")
	fmt.Fprintf(&b, "haomesh_http_in_flight %d\n", inFlight)
	fmt.Fprintf(&b, "# HELP haomesh_http_requests_total HTTP requests by method and status.\n")
	fmt.Fprintf(&b, "# TYPE haomesh_http_requests_total counter\n")
	keys := make([]requestKey, 0, len(requests))
	for key := range requests {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].method == keys[j].method {
			return keys[i].status < keys[j].status
		}
		return keys[i].method < keys[j].method
	})
	for _, key := range keys {
		obs := requests[key]
		fmt.Fprintf(&b, "haomesh_http_requests_total{method=%q,status=%q} %d\n", key.method, key.status, obs.count)
	}
	fmt.Fprintf(&b, "# HELP haomesh_http_request_duration_seconds HTTP request duration.\n")
	fmt.Fprintf(&b, "# TYPE haomesh_http_request_duration_seconds histogram\n")
	for _, key := range keys {
		obs := requests[key]
		for i, bound := range durationBuckets {
			fmt.Fprintf(&b, "haomesh_http_request_duration_seconds_bucket{method=%q,status=%q,le=%q} %d\n",
				key.method, key.status, formatFloat(bound), obs.buckets[i])
		}
		fmt.Fprintf(&b, "haomesh_http_request_duration_seconds_bucket{method=%q,status=%q,le=\"+Inf\"} %d\n",
			key.method, key.status, obs.count)
		fmt.Fprintf(&b, "haomesh_http_request_duration_seconds_sum{method=%q,status=%q} %s\n",
			key.method, key.status, formatFloat(obs.sum))
		fmt.Fprintf(&b, "haomesh_http_request_duration_seconds_count{method=%q,status=%q} %d\n",
			key.method, key.status, obs.count)
	}

	extraKeys := make([]string, 0, len(extra))
	for key := range extra {
		extraKeys = append(extraKeys, key)
	}
	sort.Strings(extraKeys)
	for _, key := range extraKeys {
		fmt.Fprintf(&b, "# TYPE %s gauge\n", key)
		fmt.Fprintf(&b, "%s %s\n", key, formatFloat(extra[key]))
	}
	_, _ = w.Write([]byte(b.String()))
}

func formatFloat(value float64) string {
	return strconv.FormatFloat(value, 'g', -1, 64)
}
