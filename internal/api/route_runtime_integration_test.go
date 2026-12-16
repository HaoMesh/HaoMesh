package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestRouteApplyIntegration(t *testing.T) {
	f := newPoolHTTPFixture(t)

	createPool := func(name string, port int) poolResponse {
		t.Helper()
		rec := f.do(t, http.MethodPost, "/api/v1/pools", f.tenantID,
			`{"name":"`+name+`","expression":"proto:vless","strategy":"select","minTrustClass":"T1","listenPort":`+
				itoa(port)+`}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s = %d: %s", name, rec.Code, rec.Body.String())
		}
		var pool poolResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &pool); err != nil {
			t.Fatal(err)
		}
		return pool
	}
	poolA := createPool("Route A", 18420)
	poolB := createPool("Route B", 18421)

	rec := f.do(t, http.MethodPost, "/api/v1/route-rules", f.tenantID,
		`{"name":"Bank","priority":10,"match":{"type":"domain_suffix","value":"bank.example"},`+
			`"targetType":"pool","targetId":"`+poolB.ID+`","minTrustClass":"T1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create route = %d: %s", rec.Code, rec.Body.String())
	}

	rec = f.do(t, http.MethodPost, "/api/v1/route-rules/apply", f.tenantID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply routes = %d: %s", rec.Code, rec.Body.String())
	}
	var applied routeApplyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatal(err)
	}
	if len(applied.Pools) != 2 {
		t.Fatalf("route apply pools = %+v", applied.Pools)
	}
	for _, p := range applied.Pools {
		if p.Status != "pending" || p.ConfigVersionID == "" || p.Version == 0 {
			t.Fatalf("route apply pool = %+v", p)
		}
	}

	for _, pool := range []poolResponse{poolA, poolB} {
		rec = f.do(t, http.MethodGet, "/api/v1/pools/"+pool.ID+"/runtime", f.tenantID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("runtime %s = %d: %s", pool.Name, rec.Code, rec.Body.String())
		}
		var status runtimeStatusResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if status.Status != "pending" || status.Version == 0 {
			t.Fatalf("runtime %s = %+v", pool.Name, status)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
