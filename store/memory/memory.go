// Package memory is an in-process store driver registered as "memory".
// Its data lives in maps and is lost when the process exits.
package memory

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/valve"
)

func init() {
	store.Register("memory", func(_ context.Context, opts store.Options) (store.Store, error) {
		return New(opts), nil
	})
}

type challengeEntry struct {
	value     int32
	updatedAt time.Time
}

// Store is a mutex-guarded in-memory implementation of store.Store.
// Expired entries are treated as absent and removed when encountered.
type Store struct {
	opts store.Options
	now  func() time.Time

	mu         sync.Mutex
	lastSweep  time.Time
	challenges map[valve.Endpoint]challengeEntry
	servers    map[valve.Endpoint]store.Server
}

var _ store.Store = (*Store)(nil)

// New returns an empty Store using the expirations in opts.
func New(opts store.Options) *Store {
	return &Store{
		opts:       opts,
		now:        time.Now,
		lastSweep:  time.Now(),
		challenges: map[valve.Endpoint]challengeEntry{},
		servers:    map[valve.Endpoint]store.Server{},
	}
}

// sweepLocked removes every expired challenge and server when at least one
// challenge expiration has passed since the previous sweep. s.mu must be held.
func (s *Store) sweepLocked(now time.Time) {
	if now.Sub(s.lastSweep) < s.opts.ChallengeExpiration {
		return
	}
	s.lastSweep = now
	for ep, c := range s.challenges {
		if now.Sub(c.updatedAt) >= s.opts.ChallengeExpiration {
			delete(s.challenges, ep)
		}
	}
	for ep, srv := range s.servers {
		if s.serverExpired(srv, now) {
			delete(s.servers, ep)
		}
	}
}

func (s *Store) serverExpired(srv store.Server, now time.Time) bool {
	return now.Sub(srv.LastHeartbeat) >= s.opts.HeartbeatExpiration
}

// PutChallenge records the challenge issued to ep, replacing any previous one.
func (s *Store) PutChallenge(_ context.Context, ep valve.Endpoint, challenge int32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.sweepLocked(now)
	s.challenges[ep] = challengeEntry{value: challenge, updatedAt: now}
	return nil
}

// TakeChallenge returns and removes the pending, non-expired challenge of ep.
func (s *Store) TakeChallenge(_ context.Context, ep valve.Endpoint) (int32, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.challenges[ep]
	if !ok {
		return 0, false, nil
	}
	delete(s.challenges, ep)
	if s.now().Sub(c.updatedAt) >= s.opts.ChallengeExpiration {
		return 0, false, nil
	}
	return c.value, true, nil
}

// UpsertServer registers ep or refreshes its info and heartbeat time.
func (s *Store) UpsertServer(_ context.Context, ep valve.Endpoint, info valve.ServerInfo) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	old, ok := s.servers[ep]
	s.sweepLocked(now)
	created := !ok || s.serverExpired(old, now)
	s.servers[ep] = store.Server{Endpoint: ep, Info: info, LastHeartbeat: now}
	return created, nil
}

// DeleteServer removes ep and reports whether it was registered and not expired.
func (s *Store) DeleteServer(_ context.Context, ep valve.Endpoint) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.servers[ep]
	if !ok {
		return false, nil
	}
	delete(s.servers, ep)
	return !s.serverExpired(old, s.now()), nil
}

// ListServers returns up to limit non-expired servers after the given
// endpoint in ascending key order, keeping those accepted by match.
func (s *Store) ListServers(_ context.Context, after valve.Endpoint, limit int, match func(store.Server) bool) ([]store.Server, error) {
	if limit <= 0 {
		return nil, nil
	}
	s.mu.Lock()
	now := s.now()
	afterKey := after.Key()
	candidates := make([]store.Server, 0, len(s.servers))
	for ep, srv := range s.servers {
		if s.serverExpired(srv, now) {
			delete(s.servers, ep)
			continue
		}
		if ep.Key() > afterKey {
			candidates = append(candidates, srv)
		}
	}
	s.mu.Unlock()

	slices.SortFunc(candidates, func(a, b store.Server) int {
		ka, kb := a.Endpoint.Key(), b.Endpoint.Key()
		switch {
		case ka < kb:
			return -1
		case ka > kb:
			return 1
		}
		return 0
	})
	out := make([]store.Server, 0, min(limit, len(candidates)))
	for _, srv := range candidates {
		if match != nil && !match(srv) {
			continue
		}
		out = append(out, srv)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// Close does nothing and returns nil.
func (s *Store) Close(context.Context) error { return nil }
