package protocol

import (
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"haomesh/internal/domain"
)

// ParsedEntry is one parsed proxy with its original payload, so ingest can
// persist a Sighting and an ingest_error without re-parsing.
type ParsedEntry struct {
	Node *domain.Node
	Name string
	Raw  any
	Err  error
}

func ParseClashEntries(data []byte) []ParsedEntry {
	var doc ClashDocument
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return []ParsedEntry{{Err: fmt.Errorf("parse clash yaml: %w", err)}}
	}
	out := make([]ParsedEntry, 0, len(doc.Proxies))
	for _, raw := range doc.Proxies {
		node, name, err := ParseClashProxy(raw)
		out = append(out, ParsedEntry{Node: node, Name: name, Raw: raw, Err: err})
	}
	return out
}

func ParseSingBoxEntries(data []byte) []ParsedEntry {
	var doc SingBoxDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return []ParsedEntry{{Err: fmt.Errorf("parse sing-box json: %w", err)}}
	}
	out := make([]ParsedEntry, 0, len(doc.Outbounds))
	for _, raw := range doc.Outbounds {
		typ := strings.ToLower(asString(raw["type"]))
		switch typ {
		case "direct", "block", "dns", "selector", "urltest":
			continue
		}
		node, tag, err := ParseSingBoxOutbound(raw)
		out = append(out, ParsedEntry{Node: node, Name: tag, Raw: raw, Err: err})
	}
	return out
}
