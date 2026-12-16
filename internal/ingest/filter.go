package ingest

import (
	"fmt"
	"regexp"
	"strings"

	"haomesh/internal/model"
	"haomesh/internal/protocol"
)

// entryFilter applies the source's ingest-time filters. Filters are deliberate
// exclusions, so a skipped entry is not recorded as an ingest error.
type entryFilter struct {
	name    *regexp.Regexp
	exclude *regexp.Regexp
	allow   map[string]bool
	deny    map[string]bool
}

func newEntryFilter(source *model.Source) (*entryFilter, error) {
	f := &entryFilter{allow: map[string]bool{}, deny: map[string]bool{}}
	if pattern := strings.TrimSpace(source.NameFilter); pattern != "" {
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid name filter: %w", err)
		}
		f.name = compiled
	}
	if pattern := strings.TrimSpace(source.NameExclude); pattern != "" {
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid name exclude: %w", err)
		}
		f.exclude = compiled
	}
	for _, value := range source.ProtocolAllow {
		f.allow[strings.ToLower(strings.TrimSpace(value))] = true
	}
	for _, value := range source.ProtocolDeny {
		f.deny[strings.ToLower(strings.TrimSpace(value))] = true
	}
	return f, nil
}

func (f *entryFilter) skip(entry protocol.ParsedEntry) bool {
	if entry.Err != nil || entry.Node == nil {
		return false // malformed entries still become classified ingest errors
	}
	protocolName := strings.ToLower(strings.TrimSpace(entry.Node.Protocol))
	if f.deny[protocolName] {
		return true
	}
	if len(f.allow) > 0 && !f.allow[protocolName] {
		return true
	}
	if f.exclude != nil && f.exclude.MatchString(entry.Name) {
		return true
	}
	if f.name != nil && !f.name.MatchString(entry.Name) {
		return true
	}
	return false
}
