package server

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/valve"
)

// recordHandler is a slog.Handler that keeps the messages of its records.
type recordHandler struct {
	mu   sync.Mutex
	msgs []string
}

func (h *recordHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *recordHandler) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h *recordHandler) WithGroup(string) slog.Handler            { return h }
func (h *recordHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.msgs = append(h.msgs, r.Message)
	return nil
}

func (h *recordHandler) count(msg string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, m := range h.msgs {
		if m == msg {
			n++
		}
	}
	return n
}

// drain reads replies on c until none arrives within wait and returns them.
func drain(t *testing.T, c *net.UDPConn, wait time.Duration) [][]byte {
	t.Helper()
	var out [][]byte
	for {
		r := readReply(t, c, wait)
		if r == nil {
			return out
		}
		out = append(out, r)
	}
}

func TestRateLimitFlood(t *testing.T) {
	const burst, flood = 5, 50
	h := &recordHandler{}
	srv, addr := startServer(t, newMemStore(), WithLogger(slog.New(h)), WithRateLimit(0.001, burst))
	c := rawConn(t, addr)
	req := valve.ListRequest{Region: valve.RegionAll}.Marshal()
	for range flood {
		if _, err := c.Write(req); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "every datagram counted", func() bool { return srv.Stats().Received == flood })
	replies := drain(t, c, 200*time.Millisecond)
	settledStats(t, srv, uint64(len(replies)))
	if len(replies) != burst {
		t.Fatalf("%d replies, want %d", len(replies), burst)
	}
	st := srv.Stats()
	if st.RateLimited != flood-burst || st.ListRequests != burst || st.Replies != burst || st.GlobalLimited != 0 || st.QueueFull != 0 {
		t.Fatalf("stats %+v", st)
	}
	if n := h.count("datagrams dropped"); n != 1 {
		t.Fatalf("%d drop summary lines, want 1", n)
	}
}

func TestGlobalRateLimitFlood(t *testing.T) {
	srv, addr := startServer(t, newMemStore(), WithGlobalRateLimit(3))
	c := rawConn(t, addr)
	req := valve.ListRequest{Region: valve.RegionAll}.Marshal()
	for range 20 {
		if _, err := c.Write(req); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "every datagram counted", func() bool { return srv.Stats().Received == 20 })
	replies := drain(t, c, 200*time.Millisecond)
	st := settledStats(t, srv, uint64(len(replies)))
	// Refill during the test may let one or two more through.
	if len(replies) < 3 || uint64(len(replies)) != st.Replies || st.GlobalLimited+st.Replies != 20 || st.RateLimited != 0 {
		t.Fatalf("%d replies, stats %+v", len(replies), st)
	}
}

func TestDefaultRateLimits(t *testing.T) {
	s := New(newMemStore())
	if s.rate != DefaultRateLimit || s.burst != DefaultRateBurst || s.globalRate != DefaultGlobalRateLimit {
		t.Fatalf("defaults %v %v %v", s.rate, s.burst, s.globalRate)
	}
}

func TestXashChallenge(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	c := rawConn(t, addr)
	echo := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	reply := exchange(t, c, append([]byte{'q', 0xFF}, echo...), time.Second)
	if len(reply) != 14 || !bytes.Equal(reply[10:], echo) {
		t.Fatalf("echo reply %x", reply)
	}
	ch, got, hasEcho, err := valve.ParseChallengeResponseEcho(reply)
	if err != nil || !hasEcho || got != 0xEFBEADDE {
		t.Fatalf("parse %x: %v %v %v", reply, got, hasEcho, err)
	}
	for _, req := range [][]byte{{'q'}, {'q', 0xFF}} {
		if r := exchange(t, c, req, time.Second); len(r) != 10 {
			t.Fatalf("reply to %x: %x", req, r)
		}
	}
	// The last challenge issued is the pending one.
	reply = exchange(t, c, append([]byte{'q', 0xFF}, echo...), time.Second)
	ch, _, _, err = valve.ParseChallengeResponseEcho(reply)
	if err != nil {
		t.Fatal(err)
	}
	registerRaw(t, c, st, ch)
}

func TestChallengeRange(t *testing.T) {
	s := New(newMemStore(), WithLogger(testLogger))
	from := valve.Endpoint{IP: [4]byte{127, 0, 0, 1}, Port: 1}
	for range 5000 {
		c, ok := s.issueChallenge(context.Background(), from)
		if !ok || c < 1 {
			t.Fatalf("challenge %d, ok %v", c, ok)
		}
	}
}

// seedAt registers servers at the given endpoints directly in st.
func seedAt(t *testing.T, st store.Store, eps ...valve.Endpoint) {
	t.Helper()
	for _, ep := range eps {
		if _, err := st.UpsertServer(context.Background(), ep, baseInfo()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCollapseAddr(t *testing.T) {
	ep := func(last byte, port uint16) valve.Endpoint {
		return valve.Endpoint{IP: [4]byte{10, 0, 0, last}, Port: port}
	}
	all := []valve.Endpoint{
		ep(1, 27015), ep(1, 27016), ep(1, 27017),
		ep(2, 27016),
		ep(3, 1), ep(3, 2),
		ep(4, 5), ep(4, 6), ep(4, 7), ep(4, 8),
		ep(5, 27015),
	}
	want := []valve.Endpoint{ep(1, 27015), ep(2, 27016), ep(3, 1), ep(4, 5), ep(5, 27015)}
	const collapse = `\collapse_addr_hash\1`
	for _, tc := range []struct {
		name   string
		page   int
		filter string
		want   []valve.Endpoint
	}{
		{"one page", MaxPageSize, collapse, want},
		{"pages of 2", 2, collapse, want},
		{"pages of 1", 1, collapse, want},
		{"no filter", MaxPageSize, "", all},
		{"no filter, pages of 2", 2, "", all},
		{"off", MaxPageSize, `\collapse_addr_hash\0`, all},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newMemStore()
			seedAt(t, st, all...)
			addr := start(t, st, WithPageSize(tc.page))
			got, _ := rawList(t, addr, valve.RegionAll, tc.filter)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestCollapseAddrWithOtherFilter(t *testing.T) {
	st := newMemStore()
	a := valve.Endpoint{IP: [4]byte{10, 0, 0, 1}, Port: 1}
	b := valve.Endpoint{IP: [4]byte{10, 0, 0, 1}, Port: 2}
	info := baseInfo()
	info.Map = "de_nuke"
	seedAt(t, st, a)
	if _, err := st.UpsertServer(context.Background(), b, info); err != nil {
		t.Fatal(err)
	}
	addr := start(t, st)
	// The first matching server of the IP is kept, not the first server.
	got, _ := rawList(t, addr, valve.RegionAll, `\map\de_nuke\collapse_addr_hash\1`)
	if len(got) != 1 || got[0] != b {
		t.Fatalf("got %v, want [%v]", got, b)
	}
}

func TestDefaultPageSizeOneReply(t *testing.T) {
	st := newMemStore()
	var eps []valve.Endpoint
	for i := range DefaultPageSize {
		eps = append(eps, valve.Endpoint{IP: [4]byte{10, 0, byte(i >> 8), byte(i)}, Port: 27015})
	}
	seedAt(t, st, eps...)
	_, addr := startServer(t, st)
	c := rawConn(t, addr)
	reply := exchange(t, c, valve.ListRequest{Region: valve.RegionAll}.Marshal(), time.Second)
	if len(reply) > 1400 {
		t.Fatalf("reply is %d bytes", len(reply))
	}
	got, final, err := valve.ParseListResponse(reply)
	if err != nil || !final || len(got) != DefaultPageSize {
		t.Fatalf("%d servers, final %v, err %v", len(got), final, err)
	}
	if DefaultPageSize != 231 {
		t.Fatalf("DefaultPageSize %d", DefaultPageSize)
	}
}

func TestStatsCounters(t *testing.T) {
	type delta = Stats
	listReq := valve.ListRequest{Region: valve.RegionAll}.Marshal()
	for _, tc := range []struct {
		name string
		// run sends the event on c, through a server backed by fs; it may
		// prepare state first and returns the stats to compare against.
		run  func(t *testing.T, srv *Server, c *net.UDPConn, fs *failingStore) Stats
		want delta
	}{
		{"list", func(t *testing.T, srv *Server, c *net.UDPConn, _ *failingStore) Stats {
			before := srv.Stats()
			exchange(t, c, listReq, time.Second)
			return before
		}, delta{Received: 1, ListRequests: 1, Replies: 1}},
		{"challenge", func(t *testing.T, srv *Server, c *net.UDPConn, _ *failingStore) Stats {
			before := srv.Stats()
			exchange(t, c, valve.MarshalChallengeRequest(), time.Second)
			return before
		}, delta{Received: 1, Challenges: 1, Replies: 1}},
		{"registration", func(t *testing.T, srv *Server, c *net.UDPConn, _ *failingStore) Stats {
			ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
			before := settledStats(t, srv, 1)
			c.Write(registrationPacket(ch))
			return before
		}, delta{Received: 1, Registrations: 1}},
		{"refresh", func(t *testing.T, srv *Server, c *net.UDPConn, fs *failingStore) Stats {
			ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
			registerRaw(t, c, fs, ch)
			ch = challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
			before := settledStats(t, srv, 2)
			c.Write(registrationPacket(ch))
			return before
		}, delta{Received: 1, Refreshes: 1}},
		{"bad challenge", func(t *testing.T, srv *Server, c *net.UDPConn, _ *failingStore) Stats {
			before := srv.Stats()
			exchange(t, c, registrationPacket(1), time.Second)
			return before
		}, delta{Received: 1, BadChallenges: 1, Challenges: 1, Replies: 1}},
		{"quit", func(t *testing.T, srv *Server, c *net.UDPConn, fs *failingStore) Stats {
			ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
			registerRaw(t, c, fs, ch)
			before := settledStats(t, srv, 1)
			c.Write(valve.MarshalQuit())
			return before
		}, delta{Received: 1, Quits: 1}},
		{"quit unknown", func(t *testing.T, srv *Server, c *net.UDPConn, _ *failingStore) Stats {
			before := srv.Stats()
			c.Write(valve.MarshalQuit())
			return before
		}, delta{Received: 1}},
		{"malformed", func(t *testing.T, srv *Server, c *net.UDPConn, _ *failingStore) Stats {
			before := srv.Stats()
			c.Write([]byte{0x99})
			return before
		}, delta{Received: 1, Malformed: 1}},
		{"store error", func(t *testing.T, srv *Server, c *net.UDPConn, fs *failingStore) Stats {
			fs.fail.Store(true)
			before := srv.Stats()
			c.Write(listReq)
			return before
		}, delta{Received: 1, StoreErrors: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := &failingStore{Store: newMemStore()}
			srv, addr := startServer(t, fs)
			c := rawConn(t, addr)
			before := tc.run(t, srv, c, fs)
			want := addStats(before, tc.want)
			eventually(t, "stats", func() bool { return srv.Stats() == want })
			// Nothing else moves afterwards.
			time.Sleep(50 * time.Millisecond)
			if got := srv.Stats(); got != want {
				t.Fatalf("stats %+v, want %+v", got, want)
			}
		})
	}

	t.Run("rate limited", func(t *testing.T) {
		srv, addr := startServer(t, newMemStore(), WithRateLimit(0.001, 1))
		c := rawConn(t, addr)
		exchange(t, c, listReq, time.Second)
		before := settledStats(t, srv, 1)
		c.Write(listReq)
		want := addStats(before, Stats{Received: 1, RateLimited: 1})
		eventually(t, "stats", func() bool { return srv.Stats() == want })
	})
	t.Run("global limited", func(t *testing.T) {
		srv, addr := startServer(t, newMemStore(), WithGlobalRateLimit(0.001))
		c := rawConn(t, addr)
		exchange(t, c, listReq, time.Second)
		before := settledStats(t, srv, 1)
		c.Write(listReq)
		want := addStats(before, Stats{Received: 1, GlobalLimited: 1})
		eventually(t, "stats", func() bool { return srv.Stats() == want })
	})
	t.Run("not IPv4 and queue full", func(t *testing.T) {
		// Not reachable over the udp4 loopback socket; drive the reader with
		// an injected read function instead.
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		block := make(chan struct{})
		s := New(&blockingStore{Store: newMemStore(), block: block}, WithLogger(testLogger), WithWorkers(1), WithRateLimit(0, 0), WithGlobalRateLimit(0))
		v4 := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1}
		v6 := &net.UDPAddr{IP: net.ParseIP("2001:db8::1"), Port: 1}
		const extra = 3
		reads := 0
		ctx, cancel := context.WithCancel(context.Background())
		s.readFrom = func(conn *net.UDPConn, buf []byte) (int, *net.UDPAddr, error) {
			reads++
			switch {
			case reads == 1:
				return copy(buf, listReqBytes()), v6, nil
			case reads <= 2+queueSizePerWorker+extra:
				// The first is taken by the worker, which blocks in the
				// store; the next queueSizePerWorker fill the queue.
				return copy(buf, listReqBytes()), v4, nil
			}
			return conn.ReadFromUDP(buf)
		}
		done := make(chan error, 1)
		go func() { done <- s.Serve(ctx, conn) }()
		eventually(t, "reads", func() bool { return s.Stats().Received == 2+queueSizePerWorker+extra })
		st := s.Stats()
		// The worker may or may not have dequeued the first datagram before
		// the queue filled, so one more or one fewer can be dropped.
		if st.NotIPv4 != 1 || st.QueueFull < extra-1 || st.QueueFull > extra+1 {
			t.Fatalf("stats %+v", st)
		}
		cancel()
		close(block)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func listReqBytes() []byte { return valve.ListRequest{Region: valve.RegionAll}.Marshal() }

// blockingStore blocks ListServers until block is closed or ctx is done.
type blockingStore struct {
	store.Store
	block chan struct{}
}

func (b *blockingStore) ListServers(ctx context.Context, after valve.Endpoint, limit int, match func(store.Server) bool) ([]store.Server, error) {
	select {
	case <-b.block:
	case <-ctx.Done():
	}
	return nil, ctx.Err()
}

func addStats(a, b Stats) Stats {
	return Stats{
		Received:      a.Received + b.Received,
		RateLimited:   a.RateLimited + b.RateLimited,
		GlobalLimited: a.GlobalLimited + b.GlobalLimited,
		QueueFull:     a.QueueFull + b.QueueFull,
		NotIPv4:       a.NotIPv4 + b.NotIPv4,
		Malformed:     a.Malformed + b.Malformed,
		StoreErrors:   a.StoreErrors + b.StoreErrors,
		ListRequests:  a.ListRequests + b.ListRequests,
		Challenges:    a.Challenges + b.Challenges,
		Registrations: a.Registrations + b.Registrations,
		Refreshes:     a.Refreshes + b.Refreshes,
		BadChallenges: a.BadChallenges + b.BadChallenges,
		Quits:         a.Quits + b.Quits,
		Replies:       a.Replies + b.Replies,
	}
}

// settledStats waits until srv has counted replies sent datagrams and returns
// its stats. The server counts a reply after writing it, so a client can read
// the reply before the counter moves.
func settledStats(t *testing.T, srv *Server, replies uint64) Stats {
	t.Helper()
	var st Stats
	eventually(t, "reply counters", func() bool {
		st = srv.Stats()
		return st.Replies >= replies
	})
	return st
}
