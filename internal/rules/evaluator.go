package rules

import "sort"

// OrderRules returns a copy ordered by ascending priority, ties broken by id.
// Lower priority values run first, so a later rule can override an earlier
// rule's add or remove (manual tags still win).
func OrderRules(in []Rule) []Rule {
	out := append([]Rule(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}
