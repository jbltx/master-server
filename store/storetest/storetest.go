// Package storetest provides a conformance suite that every store driver
// must pass.
package storetest

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/valve"
)

// Short expirations used by the expiry tests, which sleep past them.
const (
	shortExpiration = 300 * time.Millisecond
	longExpiration  = time.Hour
)

// Run runs the conformance suite. open must return a new, empty store
// configured with opts; Run closes it at the end of each subtest.
func Run(t *testing.T, open func(t *testing.T, opts store.Options) store.Store) {
	newStore := func(t *testing.T, heartbeat, challenge time.Duration) store.Store {
		t.Helper()
		s := open(t, store.Options{HeartbeatExpiration: heartbeat, ChallengeExpiration: challenge})
		t.Cleanup(func() {
			if err := s.Close(context.Background()); err != nil {
				t.Errorf("Close: %v", err)
			}
		})
		return s
	}
	long := func(t *testing.T) store.Store { return newStore(t, longExpiration, longExpiration) }

	t.Run("Challenge", func(t *testing.T) { testChallenge(t, long(t)) })
	t.Run("ChallengeExpiry", func(t *testing.T) {
		testChallengeExpiry(t, newStore(t, longExpiration, shortExpiration))
	})
	t.Run("UpsertServer", func(t *testing.T) { testUpsert(t, long(t)) })
	t.Run("ServerInfo", func(t *testing.T) { testInfo(t, long(t)) })
	t.Run("DeleteServer", func(t *testing.T) { testDelete(t, long(t)) })
	t.Run("ListOrder", func(t *testing.T) { testListOrder(t, long(t)) })
	t.Run("ListPaging", func(t *testing.T) { testListPaging(t, long(t)) })
	t.Run("ListMatch", func(t *testing.T) { testListMatch(t, long(t)) })
	t.Run("ListMatchOrder", func(t *testing.T) { testListMatchOrder(t, long(t)) })
	t.Run("ServerExpiry", func(t *testing.T) {
		testServerExpiry(t, newStore(t, shortExpiration, longExpiration))
	})
	t.Run("Concurrent", func(t *testing.T) { testConcurrent(t, long(t)) })
}

func endpoint(a, b, c, d byte, port uint16) valve.Endpoint {
	return valve.Endpoint{IP: [4]byte{a, b, c, d}, Port: port}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, s store.Store, after valve.Endpoint, limit int, match func(store.Server) bool) []store.Server {
	t.Helper()
	l, err := s.ListServers(context.Background(), after, limit, match)
	must(t, err)
	return l
}

func testChallenge(t *testing.T, s store.Store) {
	ctx := context.Background()
	ep := endpoint(1, 2, 3, 4, 27015)
	must(t, s.PutChallenge(ctx, ep, 42))
	v, ok, err := s.TakeChallenge(ctx, ep)
	must(t, err)
	if !ok || v != 42 {
		t.Fatalf("take = %d, %v; want 42, true", v, ok)
	}
	if _, ok, err := s.TakeChallenge(ctx, ep); err != nil || ok {
		t.Fatalf("second take found=%v err=%v; want not found", ok, err)
	}
	must(t, s.PutChallenge(ctx, ep, 1))
	must(t, s.PutChallenge(ctx, ep, -5))
	if v, ok, err := s.TakeChallenge(ctx, ep); err != nil || !ok || v != -5 {
		t.Fatalf("after replace take = %d, %v, %v; want -5", v, ok, err)
	}
	if _, ok, err := s.TakeChallenge(ctx, endpoint(9, 9, 9, 9, 1)); err != nil || ok {
		t.Fatalf("take unknown found=%v err=%v", ok, err)
	}
}

func testChallengeExpiry(t *testing.T, s store.Store) {
	ctx := context.Background()
	ep := endpoint(1, 2, 3, 4, 27015)
	must(t, s.PutChallenge(ctx, ep, 42))
	time.Sleep(shortExpiration + 100*time.Millisecond)
	if _, ok, err := s.TakeChallenge(ctx, ep); err != nil || ok {
		t.Fatalf("expired take found=%v err=%v", ok, err)
	}
}

func testUpsert(t *testing.T, s store.Store) {
	ctx := context.Background()
	ep := endpoint(1, 2, 3, 4, 27015)
	created, err := s.UpsertServer(ctx, ep, valve.ServerInfo{Map: "a"})
	must(t, err)
	if !created {
		t.Fatal("first upsert: created = false")
	}
	created, err = s.UpsertServer(ctx, ep, valve.ServerInfo{Map: "b"})
	must(t, err)
	if created {
		t.Fatal("second upsert: created = true")
	}
	l := list(t, s, valve.Endpoint{}, 10, nil)
	if len(l) != 1 || l[0].Info.Map != "b" || l[0].Endpoint != ep {
		t.Fatalf("list = %+v", l)
	}
	if l[0].LastHeartbeat.IsZero() || time.Since(l[0].LastHeartbeat) > time.Minute {
		t.Fatalf("LastHeartbeat = %v", l[0].LastHeartbeat)
	}
}

func testInfo(t *testing.T, s store.Store) {
	ctx := context.Background()
	ep := endpoint(1, 2, 3, 4, 27015)
	want := valve.ServerInfo{
		Protocol: 7, Challenge: -123456, Players: 12, Max: 32, Bots: 3,
		GameDir: "cstrike", Map: "de_dust2", Password: true, OS: valve.Linux,
		Lan: true, Region: valve.RegionEurope, Type: "d", Secure: true,
		Version: "1.1.2.7", Product: "cstrike",
		AppID: 10, Tags: "alltalk,increased_maxplayers", GameData: "a,b", Name: "Test server",
	}
	_, err := s.UpsertServer(ctx, ep, want)
	must(t, err)
	l := list(t, s, valve.Endpoint{}, 10, nil)
	if len(l) != 1 {
		t.Fatalf("listed %d servers", len(l))
	}
	got := reflect.ValueOf(l[0].Info)
	w := reflect.ValueOf(want)
	for i := 0; i < w.NumField(); i++ {
		if !reflect.DeepEqual(got.Field(i).Interface(), w.Field(i).Interface()) {
			t.Errorf("Info.%s = %v, want %v", w.Type().Field(i).Name, got.Field(i), w.Field(i))
		}
	}
}

func testDelete(t *testing.T, s store.Store) {
	ctx := context.Background()
	ep := endpoint(1, 2, 3, 4, 27015)
	_, err := s.UpsertServer(ctx, ep, valve.ServerInfo{})
	must(t, err)
	if d, err := s.DeleteServer(ctx, ep); err != nil || !d {
		t.Fatalf("delete existing = %v, %v", d, err)
	}
	if d, err := s.DeleteServer(ctx, ep); err != nil || d {
		t.Fatalf("delete missing = %v, %v", d, err)
	}
	if l := list(t, s, valve.Endpoint{}, 10, nil); len(l) != 0 {
		t.Fatalf("listed %d after delete", len(l))
	}
}

func testListOrder(t *testing.T, s store.Store) {
	ctx := context.Background()
	// Inserted out of order; differ by IP and by port only.
	eps := []valve.Endpoint{
		endpoint(10, 0, 0, 2, 1),
		endpoint(10, 0, 0, 1, 27016),
		endpoint(9, 255, 255, 255, 65535),
		endpoint(10, 0, 0, 1, 27015),
		endpoint(200, 1, 1, 1, 80),
	}
	for _, ep := range eps {
		_, err := s.UpsertServer(ctx, ep, valve.ServerInfo{})
		must(t, err)
	}
	want := []valve.Endpoint{eps[2], eps[3], eps[1], eps[0], eps[4]}
	l := list(t, s, valve.Endpoint{}, 100, nil)
	if len(l) != len(want) {
		t.Fatalf("listed %d, want %d", len(l), len(want))
	}
	for i := range want {
		if l[i].Endpoint != want[i] {
			t.Errorf("list[%d] = %v, want %v", i, l[i].Endpoint, want[i])
		}
	}
	// after is exclusive.
	l = list(t, s, eps[3], 100, nil)
	if len(l) != 3 || l[0].Endpoint != eps[1] {
		t.Fatalf("list after %v = %+v", eps[3], l)
	}
}

func testListPaging(t *testing.T, s store.Store) {
	ctx := context.Background()
	const n = 23
	for i := 0; i < n; i++ {
		_, err := s.UpsertServer(ctx, endpoint(10, 0, byte(i%3), byte(i), uint16(1000+i%5)), valve.ServerInfo{})
		must(t, err)
	}
	all := list(t, s, valve.Endpoint{}, 1000, nil)
	if len(all) != n {
		t.Fatalf("listed %d, want %d", len(all), n)
	}
	var walked []valve.Endpoint
	after := valve.Endpoint{}
	for pages := 0; ; pages++ {
		if pages > n {
			t.Fatal("paging does not terminate")
		}
		page := list(t, s, after, 4, nil)
		if len(page) > 4 {
			t.Fatalf("page of %d exceeds limit", len(page))
		}
		if len(page) == 0 {
			break
		}
		for _, srv := range page {
			walked = append(walked, srv.Endpoint)
		}
		after = page[len(page)-1].Endpoint
	}
	if len(walked) != n {
		t.Fatalf("walked %d, want %d", len(walked), n)
	}
	for i := range all {
		if walked[i] != all[i].Endpoint {
			t.Fatalf("walk[%d] = %v, want %v", i, walked[i], all[i].Endpoint)
		}
	}
}

func testListMatch(t *testing.T, s store.Store) {
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		info := valve.ServerInfo{GameDir: "tf"}
		if i%4 == 0 {
			info.GameDir = "cstrike"
		}
		_, err := s.UpsertServer(ctx, endpoint(10, 0, 0, byte(i+1), 27015), info)
		must(t, err)
	}
	isCS := func(srv store.Server) bool { return srv.Info.GameDir == "cstrike" }
	l := list(t, s, valve.Endpoint{}, 3, isCS)
	if len(l) != 3 {
		t.Fatalf("listed %d matches, want 3", len(l))
	}
	for i, srv := range l {
		if want := endpoint(10, 0, 0, byte(4*i+1), 27015); srv.Endpoint != want || !isCS(srv) {
			t.Errorf("match[%d] = %v (%s), want %v", i, srv.Endpoint, srv.Info.GameDir, want)
		}
	}
	rest := list(t, s, l[2].Endpoint, 10, isCS)
	if len(rest) != 2 {
		t.Fatalf("remaining matches = %d, want 2", len(rest))
	}
}

func testServerExpiry(t *testing.T, s store.Store) {
	ctx := context.Background()
	old := endpoint(1, 1, 1, 1, 1)
	_, err := s.UpsertServer(ctx, old, valve.ServerInfo{})
	must(t, err)
	time.Sleep(shortExpiration + 100*time.Millisecond)
	fresh := endpoint(2, 2, 2, 2, 2)
	_, err = s.UpsertServer(ctx, fresh, valve.ServerInfo{})
	must(t, err)
	l := list(t, s, valve.Endpoint{}, 10, nil)
	if len(l) != 1 || l[0].Endpoint != fresh {
		t.Fatalf("list = %+v, want only %v", l, fresh)
	}
	created, err := s.UpsertServer(ctx, old, valve.ServerInfo{})
	must(t, err)
	if !created {
		t.Fatal("upsert of expired server: created = false")
	}
}

func testConcurrent(t *testing.T, s store.Store) {
	ctx := context.Background()
	const workers, perWorker = 8, 25
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				ep := endpoint(10, byte(w), 0, byte(i), 27015)
				if err := s.PutChallenge(ctx, ep, int32(i)); err != nil {
					errs <- err
					return
				}
				if v, ok, err := s.TakeChallenge(ctx, ep); err != nil || !ok || v != int32(i) {
					errs <- fmt.Errorf("take %v = %d, %v, %v", ep, v, ok, err)
					return
				}
				if _, err := s.UpsertServer(ctx, ep, valve.ServerInfo{Players: int32(i)}); err != nil {
					errs <- err
					return
				}
				if _, err := s.ListServers(ctx, valve.Endpoint{}, 10, nil); err != nil {
					errs <- err
					return
				}
				if i%5 == 0 {
					if _, err := s.DeleteServer(ctx, ep); err != nil {
						errs <- err
						return
					}
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	want := workers * (perWorker - perWorker/5)
	if l := list(t, s, valve.Endpoint{}, 1000, nil); len(l) != want {
		t.Fatalf("listed %d, want %d", len(l), want)
	}
}

// testListMatchOrder checks that match sees each server at most once, in
// ascending key order. match shares unsynchronised state with the test, so
// calls from another goroutine show up as data races under -race.
func testListMatchOrder(t *testing.T, s store.Store) {
	ctx := context.Background()
	for _, ep := range []valve.Endpoint{
		endpoint(10, 0, 0, 2, 1), endpoint(10, 0, 0, 1, 2), endpoint(10, 0, 0, 1, 1),
		endpoint(9, 9, 9, 9, 9), endpoint(10, 0, 0, 3, 7), endpoint(10, 0, 0, 2, 5),
	} {
		_, err := s.UpsertServer(ctx, ep, valve.ServerInfo{})
		must(t, err)
	}
	for _, tc := range []struct {
		after valve.Endpoint
		limit int
	}{{valve.Endpoint{}, 100}, {valve.Endpoint{}, 2}, {endpoint(10, 0, 0, 1, 2), 100}} {
		var seen []valve.Endpoint
		calls := map[valve.Endpoint]int{}
		match := func(srv store.Server) bool {
			seen = append(seen, srv.Endpoint)
			calls[srv.Endpoint]++
			return srv.Endpoint.Port%2 == 1 // accept odd ports
		}
		got := list(t, s, tc.after, tc.limit, match)
		for ep, n := range calls {
			if n > 1 {
				t.Errorf("after %v limit %d: match called %d times for %v", tc.after, tc.limit, n, ep)
			}
		}
		for i := 1; i < len(seen); i++ {
			if seen[i-1].Key() >= seen[i].Key() {
				t.Errorf("after %v limit %d: match calls not ascending: %v", tc.after, tc.limit, seen)
				break
			}
		}
		for _, ep := range seen {
			if ep.Key() <= tc.after.Key() {
				t.Errorf("after %v limit %d: match called for %v", tc.after, tc.limit, ep)
			}
		}
		// Every returned server was offered to match.
		for _, srv := range got {
			if calls[srv.Endpoint] != 1 {
				t.Errorf("after %v limit %d: %v returned without one match call", tc.after, tc.limit, srv.Endpoint)
			}
		}
	}
}
