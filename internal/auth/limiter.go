package auth

import (
	"strings"
	"sync"
	"time"
)

// Limiter counts failed logins per key (username, client IP) in a sliding
// window. It is checked before contacting the identity provider, so a
// throttled attempt never reaches the directory and cannot add to its
// account-lockout counter.
type Limiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu       sync.Mutex
	failures map[string][]time.Time
}

// NewLimiter allows max failures per key within window.
func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, now: time.Now, failures: map[string][]time.Time{}}
}

// WithClock replaces the clock (for tests) and returns l.
func (l *Limiter) WithClock(now func() time.Time) *Limiter {
	l.now = now
	return l
}

// Keys builds the limiter keys for a login attempt.
func Keys(username, ip string) []string {
	return []string{"user:" + strings.ToLower(username), "ip:" + ip}
}

// Allowed reports whether all keys are below the limit, and if not, how long
// until the oldest counted failure expires.
func (l *Limiter) Allowed(keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var wait time.Duration
	for _, k := range keys {
		f := l.prune(k, now)
		if len(f) >= l.max {
			if w := f[0].Add(l.window).Sub(now); w > wait {
				wait = w
			}
		}
	}
	return wait == 0, wait
}

// Fail records a failed attempt for every key.
func (l *Limiter) Fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, k := range keys {
		l.failures[k] = append(l.prune(k, now), now)
	}
	if len(l.failures) > 10000 {
		l.gc(now)
	}
}

// Reset clears the record for keys (after a successful login, only the
// username key should be reset; the IP key keeps counting other users).
func (l *Limiter) Reset(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.failures, k)
	}
}

func (l *Limiter) prune(k string, now time.Time) []time.Time {
	f := l.failures[k]
	i := 0
	for i < len(f) && now.Sub(f[i]) >= l.window {
		i++
	}
	f = f[i:]
	if len(f) == 0 {
		delete(l.failures, k)
		return nil
	}
	l.failures[k] = f
	return f
}

func (l *Limiter) gc(now time.Time) {
	for k := range l.failures {
		l.prune(k, now)
	}
}
