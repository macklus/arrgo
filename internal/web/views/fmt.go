package views

import (
	"fmt"
	"strconv"
	"strings"
)

func fmtSscan(s string, have, all *int) (int, error) { return fmt.Sscanf(s, "%d of %d", have, all) }

// ifElse picks a string.
func ifElse(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// HumanSize formats a byte count for messages built outside the views.
func HumanSize(n int64) string { return humanSize(n) }

// thousands writes n with comma thousands separators (4,688,903).
func thousands(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
