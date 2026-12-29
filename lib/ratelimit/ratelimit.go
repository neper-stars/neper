// Package ratelimit limits how often each address can do something
package ratelimit

import (
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// forgetAfter is the time between two cleanups. Forgetting everything is simpler than keeping when each address came.
const forgetAfter = 10 * time.Minute

// Limiter counts the attempts of each address
type Limiter struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	rate     rate.Limit
	burst    int
	stop     chan struct{}
}

// New creates a limiter. Close it to stop its cleanups.
func New(perMinute float64, burst int) *Limiter {
	l := &Limiter{
		limiters: make(map[string]*rate.Limiter),
		rate:     rate.Limit(perMinute / 60),
		burst:    burst,
		stop:     make(chan struct{}),
	}
	go l.cleanup()
	return l
}

// Allow counts an attempt of this address, and tells if it can go on. A nil limiter allows everything.
func (l *Limiter) Allow(address string) bool {
	if l == nil {
		return true
	}
	who := source(address)
	l.mu.Lock()
	limiter, ok := l.limiters[who]
	if !ok {
		limiter = rate.NewLimiter(l.rate, l.burst)
		l.limiters[who] = limiter
	}
	l.mu.Unlock()
	return limiter.Allow()
}

// source groups the addresses that one person has: a home gets at least a /64 in IPv6
func source(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil || !ip.Is6() || ip.Is4In6() {
		return address
	}
	network, err := ip.WithZone("").Prefix(64)
	if err != nil {
		return address
	}
	return network.String()
}

func (l *Limiter) cleanup() {
	ticker := time.NewTicker(forgetAfter)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			l.mu.Lock()
			l.limiters = make(map[string]*rate.Limiter)
			l.mu.Unlock()
		case <-l.stop:
			return
		}
	}
}

// Close stops the cleanups
func (l *Limiter) Close() {
	close(l.stop)
}
