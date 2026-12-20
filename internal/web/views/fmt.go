package views

import (
	"fmt"
	"github.com/a-h/templ"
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

// externalURL lets through only http(s) links that come from outside (indexers, providers):
// a javascript: or data: link must never reach an href.
func externalURL(u string) templ.SafeURL {
	l := strings.ToLower(strings.TrimSpace(u))
	if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
		return templ.SafeURL(u)
	}
	return templ.SafeURL("#")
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
