package memory

import (
	"context"
	"testing"
	"time"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/store/storetest"
	"github.com/jbltx/master-server/valve"
)

func TestConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T, opts store.Options) store.Store {
		s, err := store.Open(context.Background(), "memory", opts)
		if err != nil {
			t.Fatal(err)
		}
		return s
	})
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newClocked() (*Store, *clock) {
	c := &clock{t: time.Unix(1_000_000, 0)}
	s := New(store.Options{HeartbeatExpiration: time.Minute, ChallengeExpiration: 10 * time.Second})
	s.now = c.now
	return s, c
}

var ep = valve.Endpoint{IP: [4]byte{10, 0, 0, 1}, Port: 27015}

func TestChallengeClockExpiry(t *testing.T) {
	ctx := context.Background()
	s, c := newClocked()
	_ = s.PutChallenge(ctx, ep, 7)
	c.advance(9 * time.Second)
	if v, ok, _ := s.TakeChallenge(ctx, ep); !ok || v != 7 {
		t.Fatalf("before expiry: %d %v", v, ok)
	}
	_ = s.PutChallenge(ctx, ep, 8)
	c.advance(10 * time.Second)
	if _, ok, _ := s.TakeChallenge(ctx, ep); ok {
		t.Fatal("expired challenge was found")
	}
	if len(s.challenges) != 0 {
		t.Fatal("expired challenge not removed")
	}
}

func TestServerClockExpiry(t *testing.T) {
	ctx := context.Background()
	s, c := newClocked()
	if created, _ := s.UpsertServer(ctx, ep, valve.ServerInfo{}); !created {
		t.Fatal("first upsert not created")
	}
	c.advance(59 * time.Second)
	if created, _ := s.UpsertServer(ctx, ep, valve.ServerInfo{}); created {
		t.Fatal("refresh reported created")
	}
	c.advance(59 * time.Second)
	if l, _ := s.ListServers(ctx, valve.Endpoint{}, 10, nil); len(l) != 1 {
		t.Fatalf("listed %d, want 1", len(l))
	}
	c.advance(time.Second)
	if l, _ := s.ListServers(ctx, valve.Endpoint{}, 10, nil); len(l) != 0 {
		t.Fatalf("listed %d expired", len(l))
	}
	if len(s.servers) != 0 {
		t.Fatal("expired server not removed by list")
	}
	if created, _ := s.UpsertServer(ctx, ep, valve.ServerInfo{}); !created {
		t.Fatal("upsert after expiry not created")
	}
	c.advance(time.Hour)
	if deleted, _ := s.DeleteServer(ctx, ep); deleted {
		t.Fatal("delete of expired server reported deleted")
	}
}

func TestSweepChallenges(t *testing.T) {
	ctx := context.Background()
	s, c := newClocked()
	s.lastSweep = c.t
	for i := 0; i < 100; i++ {
		_ = s.PutChallenge(ctx, valve.Endpoint{IP: [4]byte{10, 0, 0, byte(i)}, Port: 1}, int32(i))
	}
	c.advance(10 * time.Second)
	_ = s.PutChallenge(ctx, ep, 1)
	if n := len(s.challenges); n != 1 {
		t.Fatalf("challenges after sweep = %d, want 1", n)
	}
}

func TestSweepServers(t *testing.T) {
	ctx := context.Background()
	s, c := newClocked()
	s.lastSweep = c.t
	for i := 0; i < 100; i++ {
		_, _ = s.UpsertServer(ctx, valve.Endpoint{IP: [4]byte{10, 0, 0, byte(i)}, Port: 1}, valve.ServerInfo{})
	}
	c.advance(time.Minute)
	_, _ = s.UpsertServer(ctx, ep, valve.ServerInfo{})
	if n := len(s.servers); n != 1 {
		t.Fatalf("servers after sweep = %d, want 1", n)
	}
}

func TestSweepKeepsLive(t *testing.T) {
	ctx := context.Background()
	s, c := newClocked()
	s.lastSweep = c.t
	old := valve.Endpoint{IP: [4]byte{10, 0, 0, 9}, Port: 1}
	_ = s.PutChallenge(ctx, old, 1)
	_, _ = s.UpsertServer(ctx, old, valve.ServerInfo{})
	c.advance(5 * time.Second)
	live := valve.Endpoint{IP: [4]byte{10, 0, 0, 8}, Port: 1}
	_ = s.PutChallenge(ctx, live, 2)
	c.advance(5 * time.Second) // old challenge expired, live one 5s old, server 10s old
	_ = s.PutChallenge(ctx, ep, 3)
	if _, ok := s.challenges[old]; ok {
		t.Fatal("expired challenge not swept")
	}
	if _, ok := s.challenges[live]; !ok {
		t.Fatal("live challenge swept")
	}
	if _, ok := s.servers[old]; !ok {
		t.Fatal("live server swept")
	}
	if v, ok, _ := s.TakeChallenge(ctx, live); !ok || v != 2 {
		t.Fatal("live challenge lost")
	}
}
