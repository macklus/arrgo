package web

import (
	"sync"
	"time"
)

// LoginLimiter counts failed logins per IP inside a sliding window.
type LoginLimiter struct {
	Max    int
	Window time.Duration
	now    func() time.Time

	mu    sync.Mutex
	fails map[string][]time.Time
}

// NewLoginLimiter allows max failures per IP in window.
func NewLoginLimiter(max int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{Max: max, Window: window, now: time.Now, fails: map[string][]time.Time{}}
}

func (l *LoginLimiter) prune(ip string) []time.Time {
	cut := l.now().Add(-l.Window)
	f := l.fails[ip]
	i := 0
	for i < len(f) && f[i].Before(cut) {
		i++
	}
	f = f[i:]
	if len(f) == 0 {
		delete(l.fails, ip)
	} else {
		l.fails[ip] = f
	}
	return f
}

// Blocked reports whether ip used up its attempts and, if so, how long until it may retry.
func (l *LoginLimiter) Blocked(ip string) (bool, time.Duration) {
	if l == nil || l.Max <= 0 {
		return false, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.prune(ip)
	if len(f) < l.Max {
		return false, 0
	}
	return true, f[0].Add(l.Window).Sub(l.now())
}

// Attempt records an attempt for ip unless it is blocked, in one step, so that parallel
// requests cannot all slip in before the first failure is counted. A successful login
// calls Reset.
func (l *LoginLimiter) Attempt(ip string) (bool, time.Duration) {
	if l == nil || l.Max <= 0 {
		return false, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.prune(ip)
	if len(f) >= l.Max {
		return true, f[0].Add(l.Window).Sub(l.now())
	}
	l.fails[ip] = append(f, l.now())
	l.sweep()
	return false, 0
}

// sweep drops the addresses whose failures all left the window, now and then, so addresses
// that never come back (rotating IPv6) do not pile up.
func (l *LoginLimiter) sweep() {
	if len(l.fails) < 1024 {
		return
	}
	for ip := range l.fails {
		l.prune(ip)
	}
}

// Fail records a failed attempt.
func (l *LoginLimiter) Fail(ip string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[ip] = append(l.prune(ip), l.now())
	l.sweep()
}

// Reset forgets the failures of ip (after a successful login).
func (l *LoginLimiter) Reset(ip string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, ip)
}
