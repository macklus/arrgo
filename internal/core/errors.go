package core

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrUnsupported is returned by optional operations a component does not implement.
var ErrUnsupported = errors.New("unsupported operation")

// ErrNotFound is returned when something does not exist.
var ErrNotFound = errors.New("not found")

// RetryAfterError asks the caller to wait before trying again
// (HTTP Retry-After, Telegram FloodWait).
type RetryAfterError struct {
	After time.Duration
	Err   error
}

func (e *RetryAfterError) Error() string {
	return fmt.Sprintf("retry after %s: %v", e.After, e.Err)
}

func (e *RetryAfterError) Unwrap() error { return e.Err }

// RetryAfter reads an HTTP Retry-After header in seconds, kept between floor and a day:
// a missing or huge value (which would overflow to a negative wait) never makes a caller
// retry at once.
func RetryAfter(header string, floor time.Duration) time.Duration {
	s, _ := strconv.ParseInt(strings.TrimSpace(header), 10, 64)
	const day = 24 * time.Hour
	if s > int64(day/time.Second) {
		return day
	}
	return max(time.Duration(s)*time.Second, floor)
}
