package store_test

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jbltx/master-server/store"
	_ "github.com/jbltx/master-server/store/memory" // registers the "memory" driver
	"github.com/jbltx/master-server/store/storetest"
	"github.com/jbltx/master-server/valve"
)

func ExampleOpen() {
	ctx := context.Background()
	st, err := store.Open(ctx, "memory", store.Options{
		HeartbeatExpiration: 10 * time.Minute,
		ChallengeExpiration: 30 * time.Second,
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer st.Close(ctx)

	ep, _ := valve.ParseEndpoint("10.0.0.1:27015")
	created, err := st.UpsertServer(ctx, ep, valve.ServerInfo{GameDir: "cstrike", Map: "de_dust"})
	fmt.Println(created, err)

	servers, err := st.ListServers(ctx, valve.Endpoint{}, 10, nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, s := range servers {
		fmt.Println(s.Endpoint, s.Info.GameDir, s.Info.Map)
	}
	// Output:
	// true <nil>
	// 10.0.0.1:27015 cstrike de_dust
}

// mapStore is a minimal store.Store kept in maps. It shows what a driver
// must do; the memory driver is a fuller version of the same idea.
type mapStore struct {
	opts       store.Options
	mu         sync.Mutex
	challenges map[valve.Endpoint]challenge
	servers    map[valve.Endpoint]store.Server
}

type challenge struct {
	value int32
	at    time.Time
}

func newMapStore(_ context.Context, opts store.Options) (store.Store, error) {
	return &mapStore{
		opts:       opts,
		challenges: map[valve.Endpoint]challenge{},
		servers:    map[valve.Endpoint]store.Server{},
	}, nil
}

func init() {
	store.Register("mapstore", newMapStore)
}

func (s *mapStore) PutChallenge(_ context.Context, ep valve.Endpoint, value int32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.challenges[ep] = challenge{value: value, at: time.Now()}
	return nil
}

func (s *mapStore) TakeChallenge(_ context.Context, ep valve.Endpoint) (int32, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.challenges[ep]
	delete(s.challenges, ep)
	if !ok || time.Since(c.at) >= s.opts.ChallengeExpiration {
		return 0, false, nil
	}
	return c.value, true, nil
}

func (s *mapStore) expired(srv store.Server) bool {
	return time.Since(srv.LastHeartbeat) >= s.opts.HeartbeatExpiration
}

func (s *mapStore) UpsertServer(_ context.Context, ep valve.Endpoint, info valve.ServerInfo) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.servers[ep]
	s.servers[ep] = store.Server{Endpoint: ep, Info: info, LastHeartbeat: time.Now()}
	return !ok || s.expired(old), nil
}

func (s *mapStore) DeleteServer(_ context.Context, ep valve.Endpoint) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.servers[ep]
	delete(s.servers, ep)
	return ok && !s.expired(old), nil
}

func (s *mapStore) ListServers(_ context.Context, after valve.Endpoint, limit int, match func(store.Server) bool) ([]store.Server, error) {
	s.mu.Lock()
	var candidates []store.Server
	for ep, srv := range s.servers {
		if ep.Key() > after.Key() && !s.expired(srv) {
			candidates = append(candidates, srv)
		}
	}
	s.mu.Unlock()

	// Call match in ascending key order, on this goroutine, once per server.
	slices.SortFunc(candidates, func(a, b store.Server) int {
		return cmp.Compare(a.Endpoint.Key(), b.Endpoint.Key())
	})
	var out []store.Server
	for _, srv := range candidates {
		if len(out) == limit {
			break
		}
		if match == nil || match(srv) {
			out = append(out, srv)
		}
	}
	return out, nil
}

func (s *mapStore) Close(context.Context) error { return nil }

// TestMapStoreConformance runs the conformance suite against mapStore.
func TestMapStoreConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T, opts store.Options) store.Store {
		s, err := store.Open(context.Background(), "mapstore", opts)
		if err != nil {
			t.Fatal(err)
		}
		return s
	})
}
