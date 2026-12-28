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

// TemporaryError is a failure that may not happen again: a timeout, a connection cut, a
// server error. Callers may try again after a while.
type TemporaryError struct{ Err error }

func (e *TemporaryError) Error() string { return e.Err.Error() }
func (e *TemporaryError) Unwrap() error { return e.Err }

// IsTemporary reports whether err is (or wraps) a TemporaryError.
func IsTemporary(err error) bool {
	var t *TemporaryError
	return errors.As(err, &t)
}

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
