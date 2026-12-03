package auth

import (
	"sync"
	"time"
)

// RateLimiter enforces a simple sliding-window attempt limit per client IP.
type RateLimiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	entries map[string][]time.Time
}

// NewRateLimiter creates a per-key sliding-window rate limiter.
func NewRateLimiter(max int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		max:     max,
		window:  window,
		entries: make(map[string][]time.Time),
	}
}

// Allow reports whether key is within the allowed attempt budget and records the attempt.
func (rl *RateLimiter) Allow(key string) bool {
	now := time.Now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Periodically prune stale keys if map grows large.
	if len(rl.entries) > 500 {
		for k, ts := range rl.entries {
			kept := ts[:0]
			for _, t := range ts {
				if t.After(cutoff) {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				delete(rl.entries, k)
			} else {
				rl.entries[k] = kept
			}
		}
	}

	ts := rl.entries[key]
	kept := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= rl.max {
		rl.entries[key] = kept
		return false
	}
	rl.entries[key] = append(kept, now)
	return true
}
