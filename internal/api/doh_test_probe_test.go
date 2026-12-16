package api

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeDoHEndpointAAndHTTPSECH(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || len(body) < 16 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		qtype := binary.BigEndian.Uint16(body[len(body)-4 : len(body)-2])
		var answerType uint16
		var rdata []byte

		switch qtype {
		case 1:
			answerType = 1
			rdata = []byte{203, 0, 113, 7}
		case 65:
			answerType = 65
			rdata = []byte{0, 1, 0, 0, 5, 0, 2, 0xAA, 0xBB}
		default:
			http.Error(w, "unexpected qtype", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(testDoHResponse(body, answerType, rdata))
	}))
	defer server.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	result := probeDoHEndpoint(context.Background(), client, server.URL, "example.com")

	if !result.OK {
		t.Fatalf("expected ok result, got %+v", result)
	}
	if result.HTTPStatus != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", result.HTTPStatus)
	}
	if result.RCode != 0 {
		t.Fatalf("expected rcode 0, got %d", result.RCode)
	}
	if len(result.IPs) != 1 || result.IPs[0] != "203.0.113.7" {
		t.Fatalf("unexpected IPs: %#v", result.IPs)
	}
	if !result.HasHTTPSRecord {
		t.Fatal("expected HTTPS record")
	}
	if !result.HasECH {
		t.Fatal("expected ECH SvcParam")
	}
	if result.Error != "" {
		t.Fatalf("unexpected error: %s", result.Error)
	}
}

func TestProbeDoHEndpointHTTPSFailureDoesNotOverrideA(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || len(body) < 16 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		qtype := binary.BigEndian.Uint16(body[len(body)-4 : len(body)-2])
		if qtype != 1 {
			http.Error(w, "unsupported", http.StatusNotImplemented)
			return
		}

		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(testDoHResponse(body, 1, []byte{192, 0, 2, 1}))
	}))
	defer server.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	result := probeDoHEndpoint(context.Background(), client, server.URL, "example.com")

	if !result.OK {
		t.Fatalf("expected A result to stay ok, got %+v", result)
	}
	if len(result.IPs) != 1 || result.IPs[0] != "192.0.2.1" {
		t.Fatalf("unexpected IPs: %#v", result.IPs)
	}
	if result.HasHTTPSRecord {
		t.Fatal("expected no HTTPS record")
	}
	if result.HasECH {
		t.Fatal("expected no ECH")
	}
	if result.Error != "" {
		t.Fatalf("unexpected error: %s", result.Error)
	}
}

func TestProbeDoHEndpointHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer server.Close()

	result := probeDoHEndpoint(context.Background(), server.Client(), server.URL, "example.com")

	if result.OK {
		t.Fatalf("expected not ok, got %+v", result)
	}
	if result.HTTPStatus != http.StatusBadGateway {
		t.Fatalf("expected HTTP 502, got %d", result.HTTPStatus)
	}
	if result.Error == "" {
		t.Fatal("expected error message")
	}
}

func TestReadDNSNameCompression(t *testing.T) {
	message := []byte{3, 'f', 'o', 'o', 0, 0xC0, 0x00}
	name, next, err := readDNSName(message, 5)
	if err != nil {
		t.Fatalf("readDNSName returned error: %v", err)
	}
	if name != "foo" {
		t.Fatalf("expected foo, got %q", name)
	}
	if next != 7 {
		t.Fatalf("expected next offset 7, got %d", next)
	}
}

func TestReadDNSNameCompressionLoop(t *testing.T) {
	message := []byte{0xC0, 0x00}
	if _, _, err := readDNSName(message, 0); err == nil {
		t.Fatal("expected compression pointer loop error")
	}
}

func testDoHResponse(query []byte, answerType uint16, rdata []byte) []byte {
	response := append([]byte(nil), query...)
	binary.BigEndian.PutUint16(response[2:4], 0x8180)
	binary.BigEndian.PutUint16(response[6:8], 1)

	answer := []byte{0xC0, 0x0C}
	header := make([]byte, 10)
	binary.BigEndian.PutUint16(header[0:2], answerType)
	binary.BigEndian.PutUint16(header[2:4], 1)
	binary.BigEndian.PutUint32(header[4:8], 60)
	binary.BigEndian.PutUint16(header[8:10], uint16(len(rdata)))
	answer = append(answer, header...)
	answer = append(answer, rdata...)

	return append(response, answer...)
}
