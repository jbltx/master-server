package server

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newFakeClock() *fakeClock { return &fakeClock{t: time.Unix(1_000_000, 0)} }

var (
	ipA = [4]byte{10, 0, 0, 1}
	ipB = [4]byte{10, 0, 0, 2}
)

// allowN calls allow n times and counts each verdict.
func allowN(l *rateLimiter, ip [4]byte, n int) map[verdict]int {
	got := map[verdict]int{}
	for range n {
		got[l.allow(ip)]++
	}
	return got
}

func TestLimiterBurstThenDrop(t *testing.T) {
	c := newFakeClock()
	l := newRateLimiter(1, 5, 0, 100, c.now)
	got := allowN(l, ipA, 8)
	if got[allowed] != 5 || got[addrLimited] != 3 {
		t.Fatalf("got %v, want 5 allowed and 3 limited", got)
	}
}

func TestLimiterRefill(t *testing.T) {
	c := newFakeClock()
	l := newRateLimiter(2, 4, 0, 100, c.now)
	allowN(l, ipA, 4)
	if v := l.allow(ipA); v != addrLimited {
		t.Fatalf("empty bucket: %v", v)
	}
	c.advance(time.Second) // 2 tokens
	if got := allowN(l, ipA, 3); got[allowed] != 2 || got[addrLimited] != 1 {
		t.Fatalf("after 1s: %v, want 2 allowed", got)
	}
	c.advance(time.Hour) // capped at burst
	if got := allowN(l, ipA, 5); got[allowed] != 4 {
		t.Fatalf("after an hour: %v, want 4 allowed", got)
	}
}

func TestLimiterAddressesIndependent(t *testing.T) {
	c := newFakeClock()
	l := newRateLimiter(1, 3, 0, 100, c.now)
	allowN(l, ipA, 10)
	if got := allowN(l, ipB, 3); got[allowed] != 3 {
		t.Fatalf("second address limited by the first: %v", got)
	}
}

func TestLimiterZeroRateUnlimited(t *testing.T) {
	c := newFakeClock()
	for _, rate := range []float64{0, -1} {
		l := newRateLimiter(rate, 1, rate, 100, c.now)
		if got := allowN(l, ipA, 10000); got[allowed] != 10000 {
			t.Fatalf("rate %v: %v", rate, got)
		}
		if len(l.table) != 0 {
			t.Fatalf("rate %v: table has %d entries", rate, len(l.table))
		}
	}
}

func TestLimiterGlobal(t *testing.T) {
	c := newFakeClock()
	l := newRateLimiter(0, 0, 10, 100, c.now)
	got := map[verdict]int{}
	for i := range 15 {
		got[l.allow([4]byte{10, 0, 0, byte(i)})]++
	}
	if got[allowed] != 10 || got[globalLimited] != 5 {
		t.Fatalf("got %v, want 10 allowed and 5 globally limited", got)
	}
	c.advance(500 * time.Millisecond)
	if got := allowN(l, ipA, 6); got[allowed] != 5 {
		t.Fatalf("after 0.5s: %v, want 5 allowed", got)
	}

	// A fractional global rate still has a burst of 1.
	l = newRateLimiter(0, 0, 0.5, 100, c.now)
	if got := allowN(l, ipA, 3); got[allowed] != 1 {
		t.Fatalf("rate 0.5: %v, want 1 allowed", got)
	}

	// The global limit is checked first and does not charge the address.
	l = newRateLimiter(0.001, 2, 1, 100, c.now)
	if got := allowN(l, ipA, 6); got[allowed] != 1 || got[globalLimited] != 5 {
		t.Fatalf("global first: %v", got)
	}
	c.advance(time.Second)
	if v := l.allow(ipA); v != allowed {
		t.Fatalf("address charged by globally limited datagrams: %v", v)
	}
	c.advance(time.Second)
	if v := l.allow(ipA); v != addrLimited {
		t.Fatalf("address bucket not spent: %v", v)
	}
}

func TestLimiterTableCapAndOverflow(t *testing.T) {
	c := newFakeClock()
	l := newRateLimiter(1, 2, 0, 2, c.now)
	l.allow(ipA)
	l.allow(ipB)
	if len(l.table) != 2 {
		t.Fatalf("table has %d entries", len(l.table))
	}
	// Two more addresses share the overflow bucket of burst 2.
	ipC, ipD := [4]byte{10, 0, 0, 3}, [4]byte{10, 0, 0, 4}
	if v := l.allow(ipC); v != allowed {
		t.Fatal(v)
	}
	if v := l.allow(ipD); v != allowed {
		t.Fatal(v)
	}
	if v := l.allow(ipC); v != addrLimited {
		t.Fatalf("overflow bucket not shared: %v", v)
	}
	if len(l.table) != 2 {
		t.Fatalf("table grew past its cap: %d", len(l.table))
	}
	// Addresses in the table keep their own buckets.
	if v := l.allow(ipA); v != allowed {
		t.Fatalf("table address limited by overflow: %v", v)
	}
}

func TestLimiterSweep(t *testing.T) {
	c := newFakeClock()
	l := newRateLimiter(1, 2, 0, 2, c.now) // idle interval 2s
	l.allow(ipA)
	allowN(l, ipB, 2)
	c.advance(time.Second)
	// ipA refills to 2 (full) but ipB only to 1; the interval has not
	// passed yet, so nothing is swept and ipC overflows.
	ipC := [4]byte{10, 0, 0, 3}
	l.allow(ipC)
	if _, ok := l.table[ipC]; ok || len(l.table) != 2 {
		t.Fatalf("swept before the idle interval: %v", l.table)
	}
	c.advance(time.Second)
	l.allow(ipB) // keeps ipB active: 2 tokens -> 1
	c.advance(500 * time.Millisecond)
	// Now 2.5s since the last sweep: ipA is full and removed, ipB is not
	// full (1.5 tokens) and stays, ipC takes the free slot.
	l.allow(ipC)
	if _, ok := l.table[ipA]; ok {
		t.Fatal("idle entry not swept")
	}
	if _, ok := l.table[ipB]; !ok {
		t.Fatal("active entry swept")
	}
	if _, ok := l.table[ipC]; !ok {
		t.Fatal("new address not added after the sweep")
	}
	if v := l.allow(ipB); v != allowed {
		t.Fatalf("ipB lost its tokens: %v", v)
	}
	if v := l.allow(ipB); v != addrLimited {
		t.Fatalf("ipB bucket reset by the sweep: %v", v)
	}
}
