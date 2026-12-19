package server

import (
	"sync"
	"time"

	"github.com/jbltx/master-server/valve"
)

const (
	// maxEchoEntries is the most sender endpoints the echo table holds, the
	// same order of magnitude as the rate limiter's table.
	maxEchoEntries = 65536
	// echoTTL is how long the echo number of a challenge request is kept. A
	// game server sends its registration one round trip after the challenge
	// reply, so a minute covers retransmits and slow links with a wide margin,
	// while an entry made with a spoofed source address holds a slot for at
	// most a minute.
	echoTTL = time.Minute
)

// echoTable remembers, per sender endpoint, the echo number of that sender's
// latest challenge request in the Xash3D FWGS form ('q' 0xFF and a number),
// so that the fresh challenge sent after a bad registration can carry it back
// in the 14-byte reply.
//
// The table lives in this process, not in the store. When several processes
// share one database, a process that did not see the challenge request has no
// entry and answers with the 10-byte reply.
//
// It is bounded because source addresses can be spoofed: it holds at most
// maxEntries endpoints, an entry expires ttl after it was written, and when a
// new endpoint arrives and ttl has passed since the last sweep, expired
// entries are removed, so sweeps cost amortised constant time per insert. If
// the table is still full, the new entry is not stored and that sender gets
// the 10-byte reply. It is safe for concurrent use.
type echoTable struct {
	now        func() time.Time
	ttl        time.Duration
	maxEntries int

	mu        sync.Mutex
	entries   map[valve.Endpoint]echoEntry
	lastSweep time.Time
}

type echoEntry struct {
	echo uint32
	at   time.Time
}

// newEchoTable returns an empty table. A nil now means time.Now.
func newEchoTable(maxEntries int, ttl time.Duration, now func() time.Time) *echoTable {
	if now == nil {
		now = time.Now
	}
	return &echoTable{
		now:        now,
		ttl:        ttl,
		maxEntries: max(maxEntries, 1),
		entries:    map[valve.Endpoint]echoEntry{},
		lastSweep:  now(),
	}
}

// put records echo as the number to send back to ep.
func (t *echoTable) put(ep valve.Endpoint, echo uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if _, ok := t.entries[ep]; !ok {
		if now.Sub(t.lastSweep) >= t.ttl {
			t.sweep(now)
		}
		if len(t.entries) >= t.maxEntries {
			return
		}
	}
	t.entries[ep] = echoEntry{echo: echo, at: now}
}

// get returns the echo number recorded for ep, if it has not expired.
func (t *echoTable) get(ep valve.Endpoint) (uint32, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[ep]
	if !ok {
		return 0, false
	}
	if t.now().Sub(e.at) >= t.ttl {
		delete(t.entries, ep)
		return 0, false
	}
	return e.echo, true
}

// forget removes the entry of ep.
func (t *echoTable) forget(ep valve.Endpoint) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, ep)
}

func (t *echoTable) len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

// sweep removes expired entries. The caller holds t.mu.
func (t *echoTable) sweep(now time.Time) {
	t.lastSweep = now
	for ep, e := range t.entries {
		if now.Sub(e.at) >= t.ttl {
			delete(t.entries, ep)
		}
	}
}
