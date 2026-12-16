package ingest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"nodehub/internal/model"
)

type nameRule struct {
	pattern     *regexp.Regexp
	replacement string
}

// nameProcessor applies a source's regex renames and optional in-import
// uniqueness suffix to generated display names.
type nameProcessor struct {
	rules  []nameRule
	unique bool
	seen   map[string]int
}

func newNameProcessor(source *model.Source) (*nameProcessor, error) {
	p := &nameProcessor{unique: source.UniqueNames, seen: map[string]int{}}
	for _, item := range source.NameReplacements {
		if strings.TrimSpace(item.Pattern) == "" {
			continue
		}
		compiled, err := regexp.Compile(item.Pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid name replacement %q: %w", item.Pattern, err)
		}
		p.rules = append(p.rules, nameRule{pattern: compiled, replacement: item.Replacement})
	}
	return p, nil
}

func (p *nameProcessor) apply(name string) string {
	if p == nil {
		return name
	}
	for _, rule := range p.rules {
		name = rule.pattern.ReplaceAllString(name, rule.replacement)
	}
	name = strings.TrimSpace(name)
	if name == "" || !p.unique {
		return name
	}
	p.seen[name]++
	if count := p.seen[name]; count > 1 {
		return truncateRunes(name+" #"+strconv.Itoa(count), maxDisplayNameRunes)
	}
	return name
}
