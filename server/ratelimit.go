package server

import "time"

// maxLimiterEntries is the most source addresses the per-address table holds.
const maxLimiterEntries = 65536

// verdict is the outcome of rateLimiter.allow.
type verdict int

const (
	allowed verdict = iota
	globalLimited
	addrLimited
)

// bucket is a token bucket. tokens is the count at time last.
type bucket struct {
	tokens float64
	last   time.Time
}

// take refills b to now at rate, capped at burst, and spends one token if
// there is one.
func (b *bucket) take(now time.Time, rate, burst float64) bool {
	b.refill(now, rate, burst)
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (b *bucket) refill(now time.Time, rate, burst float64) {
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens = min(burst, b.tokens+dt*rate)
	}
	b.last = now
}

// full reports whether b would be full at now, without changing it.
func (b *bucket) full(now time.Time, rate, burst float64) bool {
	return b.tokens+now.Sub(b.last).Seconds()*rate >= burst
}

// rateLimiter applies a global token bucket and then one token bucket per
// source IPv4 address. It is not safe for concurrent use; the server's reader
// goroutine is its only user.
//
// The per-address table holds at most maxEntries addresses. When an address
// not in the table arrives and an idle interval (burst/rate) has passed since
// the last sweep, the table is swept, whether it is full or not: entries whose
// bucket has refilled to full are removed, since a fresh bucket behaves the
// same. Sweeps therefore happen at most once per idle interval, so their cost
// is amortised over the datagrams of that interval. Addresses that still find the table full
// share one overflow bucket with the same rate and burst.
type rateLimiter struct {
	now func() time.Time

	rate, burst             float64 // per address; rate <= 0 disables
	globalRate, globalBurst float64 // rate <= 0 disables

	global     bucket
	table      map[[4]byte]*bucket
	overflow   bucket
	maxEntries int
	idle       time.Duration // time for an empty bucket to refill
	lastSweep  time.Time
}

// newRateLimiter returns a limiter. perSecond or globalPerSecond <= 0 turns
// that limit off. A nil now means time.Now.
func newRateLimiter(perSecond float64, burst int, globalPerSecond float64, maxEntries int, now func() time.Time) *rateLimiter {
	if now == nil {
		now = time.Now
	}
	l := &rateLimiter{
		now:        now,
		rate:       perSecond,
		burst:      float64(max(burst, 1)),
		globalRate: globalPerSecond,
		table:      map[[4]byte]*bucket{},
		maxEntries: max(maxEntries, 1),
	}
	l.globalBurst = max(globalPerSecond, 1)
	t := now()
	l.global = bucket{tokens: l.globalBurst, last: t}
	l.overflow = bucket{tokens: l.burst, last: t}
	l.lastSweep = t
	if l.rate > 0 {
		l.idle = time.Duration(l.burst / l.rate * float64(time.Second))
	}
	return l
}

// allow charges one datagram from ip and reports whether it may be handled.
func (l *rateLimiter) allow(ip [4]byte) verdict {
	now := l.now()
	if l.globalRate > 0 && !l.global.take(now, l.globalRate, l.globalBurst) {
		return globalLimited
	}
	if l.rate <= 0 {
		return allowed
	}
	if !l.addrBucket(ip, now).take(now, l.rate, l.burst) {
		return addrLimited
	}
	return allowed
}

// addrBucket returns the bucket of ip, adding one when there is room and
// falling back to the overflow bucket when there is none.
func (l *rateLimiter) addrBucket(ip [4]byte, now time.Time) *bucket {
	if b, ok := l.table[ip]; ok {
		return b
	}
	if now.Sub(l.lastSweep) >= l.idle {
		l.sweep(now)
	}
	if len(l.table) >= l.maxEntries {
		return &l.overflow
	}
	b := &bucket{tokens: l.burst, last: now}
	l.table[ip] = b
	return b
}

// sweep removes the entries whose bucket is full again.
func (l *rateLimiter) sweep(now time.Time) {
	l.lastSweep = now
	for ip, b := range l.table {
		if b.full(now, l.rate, l.burst) {
			delete(l.table, ip)
		}
	}
}
