package views

import "fmt"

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
