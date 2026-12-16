package chain

// trustClasses is ordered best to worst: T0 is the most trusted class and T4
// the least. A chain's trust is the worst class among its selected hops.
var trustClasses = [...]string{"T0", "T1", "T2", "T3", "T4"}

// TrustRank maps a trust class to 0 (T0) .. 4 (T4). ok is false for unknown
// values; stored nodes are constrained to T0..T4, but callers should not panic
// on bad input.
func TrustRank(class string) (rank int, ok bool) {
	for i, c := range trustClasses {
		if c == class {
			return i, true
		}
	}
	return 0, false
}

// WorstTrust returns the lowest trust class in classes. Unknown values are
// ignored; an empty input returns an empty string.
func WorstTrust(classes []string) string {
	worst := -1
	for _, c := range classes {
		rank, ok := TrustRank(c)
		if !ok {
			continue
		}
		if rank > worst {
			worst = rank
		}
	}
	if worst < 0 {
		return ""
	}
	return trustClasses[worst]
}
