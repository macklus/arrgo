package core

import (
	"errors"
	"fmt"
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
