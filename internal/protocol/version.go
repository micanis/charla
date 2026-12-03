package protocol

import (
	"strconv"
	"strings"
)

// VersionSupported reports whether a daemon version is in the supported range.
// An empty or unparsable version is treated as supported.
func VersionSupported(v string) bool {
	if v == "" {
		return true
	}
	p, ok := parseVersion(v)
	if !ok {
		return true
	}
	lo, _ := parseVersion(MinPaseo)
	hi, _ := parseVersion(MaxPaseoExclusive)
	return compare(p, lo) >= 0 && compare(p, hi) < 0
}

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func compare(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}
