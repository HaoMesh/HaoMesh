package ingest

import (
	"errors"
	"testing"

	"nodehub/internal/domain"
	"nodehub/internal/model"
	"nodehub/internal/protocol"
)

func TestEntryFilter(t *testing.T) {
	source := &model.Source{
		NameFilter:    `(?i)netflix|disney`,
		NameExclude:   `剩余|到期|blocked`,
		ProtocolAllow: []string{"vmess", "vless"},
		ProtocolDeny:  []string{"vless"},
	}
	filter, err := newEntryFilter(source)
	if err != nil {
		t.Fatalf("filter: %v", err)
	}

	cases := []struct {
		name     string
		protocol string
		nodeName string
		skip     bool
	}{
		{"allowed protocol and matching name", "vmess", "Netflix JP", false},
		{"excluded by blacklist even if matching allow", "vmess", "Netflix 到期提醒", true},
		{"denied protocol", "vless", "Disney US", true},
		{"not in allow list", "ss", "Netflix US", true},
		{"name does not match", "vmess", "plain node", true},
	}
	for _, tc := range cases {
		entry := protocol.ParsedEntry{
			Node: &domain.Node{Protocol: tc.protocol},
			Name: tc.nodeName,
		}
		if got := filter.skip(entry); got != tc.skip {
			t.Fatalf("%s: skip = %v, want %v", tc.name, got, tc.skip)
		}
	}

	// Malformed entries are not silently filtered; they must be recorded as
	// ingest errors by the caller.
	if filter.skip(protocol.ParsedEntry{Err: errors.New("test")}) {
		t.Fatal("malformed entry must not be filtered")
	}

	empty, err := newEntryFilter(&model.Source{})
	if err != nil {
		t.Fatalf("empty filter: %v", err)
	}
	if empty.skip(protocol.ParsedEntry{Node: &domain.Node{Protocol: "ss"}, Name: "anything"}) {
		t.Fatal("empty filter must keep every entry")
	}

	if _, err := newEntryFilter(&model.Source{NameFilter: "["}); err == nil {
		t.Fatal("invalid regex must be rejected")
	}
	if _, err := newEntryFilter(&model.Source{NameExclude: "["}); err == nil {
		t.Fatal("invalid exclude regex must be rejected")
	}
}
