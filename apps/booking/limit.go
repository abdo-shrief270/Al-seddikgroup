package main

import (
	"sync"
	"time"
)

// limiter counts what was let through: for each visitor, and for everybody together. In memory: a restart forgets it.
type limiter struct {
	mu            sync.Mutex
	each, all     int
	within, whole time.Duration
	seen          map[string][]time.Time
	total         []time.Time
}

func newLimiter(each int, within time.Duration, all int, whole time.Duration) *limiter {
	return &limiter{each: each, within: within, all: all, whole: whole, seen: map[string][]time.Time{}}
}

func after(times []time.Time, t time.Time) []time.Time {
	for i, x := range times {
		if x.After(t) {
			return times[i:]
		}
	}
	return nil
}

func (l *limiter) allow(visitor string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total = after(l.total, now.Add(-l.whole))
	for v, times := range l.seen { // never more names than l.all lets through
		if left := after(times, now.Add(-l.within)); left == nil {
			delete(l.seen, v)
		} else {
			l.seen[v] = left
		}
	}
	if len(l.total) >= l.all || len(l.seen[visitor]) >= l.each {
		return false
	}
	l.total = append(l.total, now)
	l.seen[visitor] = append(l.seen[visitor], now)
	return true
}
