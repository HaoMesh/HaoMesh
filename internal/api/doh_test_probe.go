package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"nodehub/internal/dnsname"
	"nodehub/internal/netguard"
)

type testHostDoHRequest struct {
	Resolver string `json:"resolver"`
	Domain   string `json:"domain"`
}

type testHostDoHResponse struct {
	OK             bool     `json:"ok"`
	Resolver       string   `json:"resolver"`
	Domain         string   `json:"domain"`
	LatencyMs      int64    `json:"latencyMs"`
	HTTPStatus     int      `json:"httpStatus"`
	RCode          int      `json:"rcode"`
	IPs            []string `json:"ips"`
	HasHTTPSRecord bool     `json:"hasHttpsRecord"`
	HasECH         bool     `json:"hasEch"`
	Error          string   `json:"error,omitempty"`
}

func handleTestHostDoH(w http.ResponseWriter, r *http.Request) {
	var input testHostDoHRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	if err := decoder.Decode(&input); err != nil {
		writeDoHError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	resolver := strings.TrimSpace(input.Resolver)
	if resolver == "" {
		writeDoHError(w, http.StatusBadRequest, "resolver is required")
		return
	}
	if len(resolver) > 253 {
		writeDoHError(w, http.StatusBadRequest, "resolver is too long")
		return
	}

	parsedURL, err := url.Parse(resolver)
	if err != nil {
		writeDoHError(w, http.StatusBadRequest, "resolver must be a valid URL")
		return
	}
	scheme := strings.ToLower(parsedURL.Scheme)
	hostname := parsedURL.Hostname()
	if parsedURL.Host == "" || hostname == "" || (scheme != "http" && scheme != "https") {
		writeDoHError(w, http.StatusBadRequest, "resolver must be an http or https URL")
		return
	}

	domain, err := normalizeProbeDomain(input.Domain)
	if err != nil {
		writeDoHError(w, http.StatusBadRequest, "invalid domain: "+err.Error())
		return
	}

	guard := netguard.New(netguard.Config{})
	if err := guard.CheckHostname(hostname); err != nil {
		writeDoHError(w, http.StatusBadRequest, "resolver host is not allowed: "+err.Error())
		return
	}

	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			DialContext: guard.DialContext,
		},
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("stopped after 3 redirects")
			}
			redirectScheme := strings.ToLower(request.URL.Scheme)
			if redirectScheme != "http" && redirectScheme != "https" {
				return errors.New("redirect to unsupported scheme")
			}
			if err := guard.CheckHostname(request.URL.Hostname()); err != nil {
				return fmt.Errorf("redirect target is not allowed: %w", err)
			}
			return nil
		},
	}

	result := probeDoHEndpoint(r.Context(), client, resolver, domain)
	writeDoHJSON(w, http.StatusOK, result)
}

func normalizeProbeDomain(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		value = "linux.do"
	}
	if len(value) >= 2 {
		prefix := value[:2]
		if prefix == "+." || prefix == "*." {
			value = value[2:]
		}
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("domain is empty")
	}
	return dnsname.Normalize(value)
}

func probeDoHEndpoint(
	ctx context.Context,
	client *http.Client,
	resolverURL string,
	domain string,
) testHostDoHResponse {
	result := testHostDoHResponse{
		Resolver: resolverURL,
		Domain:   domain,
		IPs:      []string{},
	}

	query, queryID, err := buildDNSQuery(domain, 1)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	started := time.Now()
	body, status, err := doDoHQuery(ctx, client, resolverURL, query)
	result.LatencyMs = time.Since(started).Milliseconds()
	result.HTTPStatus = status
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if status != http.StatusOK {
		result.Error = fmt.Sprintf("HTTP %d", status)
		return result
	}

	responseID, rcode, answers, err := parseDNSResponse(body)
	result.RCode = rcode
	if err != nil {
		result.Error = "invalid DNS response: " + err.Error()
		return result
	}
	if responseID != queryID {
		result.Error = "DNS response ID mismatch"
		return result
	}

	seen := make(map[string]struct{})
	for _, answer := range answers {
		if answer.Type != 1 || answer.Class != 1 || len(answer.Data) != 4 {
			continue
		}
		ip := netip.AddrFrom4([4]byte(answer.Data)).String()
		if _, exists := seen[ip]; exists {
			continue
		}
		seen[ip] = struct{}{}
		result.IPs = append(result.IPs, ip)
	}

	if rcode != 0 {
		result.Error = fmt.Sprintf("DNS rcode %d", rcode)
		return result
	}
	result.OK = true

	httpsQuery, httpsQueryID, err := buildDNSQuery(domain, 65)
	if err != nil {
		return result
	}

	httpsBody, httpsStatus, err := doDoHQuery(ctx, client, resolverURL, httpsQuery)
	if err != nil || httpsStatus != http.StatusOK {
		return result
	}

	httpsResponseID, httpsRCode, httpsAnswers, err := parseDNSResponse(httpsBody)
	if err != nil || httpsResponseID != httpsQueryID || httpsRCode != 0 {
		return result
	}

	for _, answer := range httpsAnswers {
		if answer.Type != 65 || answer.Class != 1 {
			continue
		}
		result.HasHTTPSRecord = true
		if httpsHasECH(httpsBody, answer) {
			result.HasECH = true
		}
	}

	return result
}

func doDoHQuery(
	ctx context.Context,
	client *http.Client,
	resolverURL string,
	query []byte,
) ([]byte, int, error) {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		resolverURL,
		bytes.NewReader(query),
	)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Content-Type", "application/dns-message")
	request.Header.Set("Accept", "application/dns-message")

	response, err := client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return nil, response.StatusCode, err
	}
	return body, response.StatusCode, nil
}

func buildDNSQuery(domain string, qtype uint16) ([]byte, uint16, error) {
	name := strings.TrimSuffix(strings.TrimSpace(domain), ".")
	if name == "" {
		return nil, 0, errors.New("empty domain")
	}

	qname := make([]byte, 0, len(name)+2)
	for _, label := range strings.Split(name, ".") {
		if label == "" {
			return nil, 0, errors.New("empty DNS label")
		}
		if len(label) > 63 {
			return nil, 0, errors.New("DNS label too long")
		}
		qname = append(qname, byte(len(label)))
		qname = append(qname, label...)
	}
	qname = append(qname, 0)
	if len(qname) > 255 {
		return nil, 0, errors.New("DNS name too long")
	}

	var idBytes [2]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return nil, 0, fmt.Errorf("generate DNS id: %w", err)
	}
	id := binary.BigEndian.Uint16(idBytes[:])

	msg := make([]byte, 12, 12+len(qname)+4)
	binary.BigEndian.PutUint16(msg[0:2], id)
	binary.BigEndian.PutUint16(msg[2:4], 0x0100)
	binary.BigEndian.PutUint16(msg[4:6], 1)
	msg = append(msg, qname...)

	var tail [4]byte
	binary.BigEndian.PutUint16(tail[0:2], qtype)
	binary.BigEndian.PutUint16(tail[2:4], 1)
	msg = append(msg, tail[:]...)

	return msg, id, nil
}

type dnsAnswer struct {
	Type       uint16
	Class      uint16
	DataOffset int
	Data       []byte
}

func parseDNSResponse(msg []byte) (id uint16, rcode int, answers []dnsAnswer, err error) {
	if len(msg) < 12 {
		return 0, 0, nil, errors.New("short DNS header")
	}

	id = binary.BigEndian.Uint16(msg[0:2])
	flags := binary.BigEndian.Uint16(msg[2:4])
	rcode = int(flags & 0x000F)
	questionCount := int(binary.BigEndian.Uint16(msg[4:6]))
	answerCount := int(binary.BigEndian.Uint16(msg[6:8]))
	offset := 12

	for i := 0; i < questionCount; i++ {
		_, offset, err = readDNSName(msg, offset)
		if err != nil {
			return id, rcode, nil, err
		}
		if offset+4 > len(msg) {
			return id, rcode, nil, errors.New("short DNS question")
		}
		offset += 4
	}

	for i := 0; i < answerCount; i++ {
		_, offset, err = readDNSName(msg, offset)
		if err != nil {
			return id, rcode, nil, err
		}
		if offset+10 > len(msg) {
			return id, rcode, nil, errors.New("short DNS answer")
		}

		recordType := binary.BigEndian.Uint16(msg[offset : offset+2])
		class := binary.BigEndian.Uint16(msg[offset+2 : offset+4])
		rdLength := int(binary.BigEndian.Uint16(msg[offset+8 : offset+10]))
		offset += 10
		if offset+rdLength > len(msg) {
			return id, rcode, nil, errors.New("truncated DNS rdata")
		}

		answers = append(answers, dnsAnswer{
			Type:       recordType,
			Class:      class,
			DataOffset: offset,
			Data:       msg[offset : offset+rdLength],
		})
		offset += rdLength
	}

	return id, rcode, answers, nil
}

func readDNSName(msg []byte, offset int) (string, int, error) {
	if offset < 0 || offset >= len(msg) {
		return "", offset, errors.New("DNS name offset out of range")
	}

	labels := make([]string, 0, 4)
	next := -1
	jumps := 0

	for {
		if offset < 0 || offset >= len(msg) {
			return "", next, errors.New("DNS name offset out of range")
		}

		length := int(msg[offset])
		switch length & 0xC0 {
		case 0x00:
			if length == 0 {
				offset++
				if next < 0 {
					next = offset
				}
				return strings.Join(labels, "."), next, nil
			}
			if length > 63 {
				return "", next, errors.New("DNS label too long")
			}
			offset++
			if offset+length > len(msg) {
				return "", next, errors.New("truncated DNS label")
			}
			labels = append(labels, string(msg[offset:offset+length]))
			offset += length

		case 0xC0:
			if offset+1 >= len(msg) {
				return "", next, errors.New("truncated DNS compression pointer")
			}
			pointer := int(binary.BigEndian.Uint16(msg[offset:offset+2]) & 0x3FFF)
			if next < 0 {
				next = offset + 2
			}
			jumps++
			if jumps > 16 {
				return "", next, errors.New("DNS compression pointer loop")
			}
			if pointer >= len(msg) {
				return "", next, errors.New("DNS compression pointer out of range")
			}
			offset = pointer

		default:
			return "", next, errors.New("unsupported DNS label type")
		}
	}
}

func httpsHasECH(msg []byte, answer dnsAnswer) bool {
	if len(answer.Data) < 3 {
		return false
	}

	_, offset, err := readDNSName(msg, answer.DataOffset+2)
	if err != nil {
		return false
	}

	end := answer.DataOffset + len(answer.Data)
	for offset+4 <= end {
		key := binary.BigEndian.Uint16(msg[offset : offset+2])
		valueLength := int(binary.BigEndian.Uint16(msg[offset+2 : offset+4]))
		valueOffset := offset + 4
		if valueOffset+valueLength > end {
			return false
		}
		if key == 5 {
			return true
		}
		offset = valueOffset + valueLength
	}
	return false
}

func writeDoHJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeDoHError(w http.ResponseWriter, status int, message string) {
	writeDoHJSON(w, status, map[string]string{"error": message})
}
