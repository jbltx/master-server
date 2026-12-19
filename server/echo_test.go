package server

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jbltx/master-server/valve"
)

// syncClock is a settable clock safe for concurrent reads.
type syncClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *syncClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *syncClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// echoServer returns a Server driven through handle, with a fake clock on its echo table.
func echoServer(t *testing.T, opts ...Option) (*Server, *syncClock) {
	t.Helper()
	clk := &syncClock{t: time.Unix(1_000_000, 0)}
	s := New(newMemStore(), append([]Option{WithLogger(testLogger)}, opts...)...)
	s.echoes = newEchoTable(maxEchoEntries, echoTTL, clk.now)
	return s, clk
}

var echoFrom = valve.Endpoint{IP: [4]byte{10, 0, 0, 1}, Port: 27015}

func echoRequest(n uint32) []byte {
	return valve.ChallengeRequest{HasEcho: true, Echo: n}.Marshal()
}

// badRegistrationReply sends a registration with a wrong challenge and returns the reply.
func badRegistrationReply(t *testing.T, s *Server, from valve.Endpoint) []byte {
	t.Helper()
	reply := s.handle(context.Background(), from, registrationPacket(-5))
	if reply == nil {
		t.Fatal("no reply to a bad registration")
	}
	return reply
}

func TestEchoAfterBadRegistration(t *testing.T) {
	s, _ := echoServer(t)
	ctx := context.Background()
	first, _, _, err := valve.ParseChallengeResponseEcho(s.handle(ctx, echoFrom, echoRequest(0xCAFEF00D)))
	if err != nil {
		t.Fatal(err)
	}
	reply := badRegistrationReply(t, s, echoFrom)
	ch, echo, hasEcho, err := valve.ParseChallengeResponseEcho(reply)
	if err != nil || len(reply) != 14 || !hasEcho || echo != 0xCAFEF00D {
		t.Fatalf("reply %x: echo %x %v %v", reply, echo, hasEcho, err)
	}
	if ch != first {
		t.Fatalf("bad registration got challenge %d, want the pending %d", ch, first)
	}
	if r := s.handle(ctx, echoFrom, registrationPacket(ch)); r != nil {
		t.Fatalf("reply to a valid registration: %x", r)
	}
	if st := s.Stats(); st.Registrations != 1 || st.BadChallenges != 1 || st.Challenges != 1 {
		t.Fatalf("stats %+v", st)
	}
	// The successful registration forgot the number.
	if r := badRegistrationReply(t, s, echoFrom); len(r) != 10 {
		t.Fatalf("reply after registration is %d bytes", len(r))
	}
}

func TestEchoPlainRequestForgets(t *testing.T) {
	s, _ := echoServer(t)
	ctx := context.Background()
	s.handle(ctx, echoFrom, echoRequest(7))
	for _, req := range [][]byte{{'q'}, {'q', 0xFF}} {
		if r := s.handle(ctx, echoFrom, req); len(r) != 10 {
			t.Fatalf("reply to %x: %x", req, r)
		}
		if r := badRegistrationReply(t, s, echoFrom); len(r) != 10 {
			t.Fatalf("bad registration after %x: %x", req, r)
		}
		s.handle(ctx, echoFrom, echoRequest(7))
	}
	// Another endpoint on the same address has no number.
	other := valve.Endpoint{IP: echoFrom.IP, Port: echoFrom.Port + 1}
	if r := badRegistrationReply(t, s, other); len(r) != 10 {
		t.Fatalf("other port got %x", r)
	}
}

func TestEchoExpiry(t *testing.T) {
	s, clk := echoServer(t)
	s.handle(context.Background(), echoFrom, echoRequest(9))
	clk.advance(echoTTL - time.Second)
	if r := badRegistrationReply(t, s, echoFrom); len(r) != 14 {
		t.Fatalf("before expiry: %x", r)
	}
	clk.advance(time.Second)
	if r := badRegistrationReply(t, s, echoFrom); len(r) != 10 {
		t.Fatalf("after expiry: %x", r)
	}
}

func TestEchoQuitForgets(t *testing.T) {
	s, _ := echoServer(t)
	ctx := context.Background()
	s.handle(ctx, echoFrom, echoRequest(9))
	s.handle(ctx, echoFrom, valve.MarshalQuit())
	if r := badRegistrationReply(t, s, echoFrom); len(r) != 10 {
		t.Fatalf("after quit: %x", r)
	}
}

func TestEchoTableBound(t *testing.T) {
	clk := &syncClock{t: time.Unix(1_000_000, 0)}
	const max = 16
	tbl := newEchoTable(max, echoTTL, clk.now)
	for i := range max {
		tbl.put(valve.Endpoint{IP: [4]byte{10, 0, 0, byte(i)}, Port: 1}, uint32(i))
	}
	late := valve.Endpoint{IP: [4]byte{10, 0, 1, 0}, Port: 1}
	tbl.put(late, 1)
	if _, ok := tbl.get(late); ok || tbl.len() != max {
		t.Fatalf("full table stored a new entry, len %d", tbl.len())
	}
	// A known endpoint may still update its number.
	known := valve.Endpoint{IP: [4]byte{10, 0, 0, 3}, Port: 1}
	tbl.put(known, 99)
	if e, ok := tbl.get(known); !ok || e != 99 {
		t.Fatalf("known endpoint: %v %v", e, ok)
	}
	// Once the entries expire, the sweep makes room.
	clk.advance(echoTTL)
	tbl.put(late, 1)
	if e, ok := tbl.get(late); !ok || e != 1 || tbl.len() != 1 {
		t.Fatalf("after sweep: %v %v len %d", e, ok, tbl.len())
	}
}

func TestEchoTableFullFallsBack(t *testing.T) {
	s, clk := echoServer(t)
	s.echoes = newEchoTable(2, echoTTL, clk.now)
	ctx := context.Background()
	for i := range 2 {
		s.handle(ctx, valve.Endpoint{IP: [4]byte{10, 0, 0, byte(i)}, Port: 1}, echoRequest(1))
	}
	// The reply to the request still echoes; only the memory is skipped.
	if r := s.handle(ctx, echoFrom, echoRequest(5)); len(r) != 14 {
		t.Fatalf("echo request reply %x", r)
	}
	if r := badRegistrationReply(t, s, echoFrom); len(r) != 10 {
		t.Fatalf("full table: %x", r)
	}
	if n := s.echoes.len(); n != 2 {
		t.Fatalf("table grew to %d", n)
	}
}

func TestEchoConcurrent(t *testing.T) {
	s, clk := echoServer(t)
	s.echoes = newEchoTable(64, echoTTL, clk.now)
	ctx := context.Background()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 200 {
				ep := valve.Endpoint{IP: [4]byte{10, byte(g), 0, byte(i)}, Port: 1}
				s.handle(ctx, ep, echoRequest(uint32(i)))
				if i%3 == 0 {
					clk.advance(time.Second)
				}
				s.handle(ctx, ep, registrationPacket(-5))
				if i%2 == 0 {
					s.handle(ctx, ep, valve.MarshalQuit())
				}
			}
		})
	}
	wg.Wait()
	if n := s.echoes.len(); n > 64 {
		t.Fatalf("table grew to %d", n)
	}
}

// TestEchoOverUDP runs the exchange end to end on a socket.
func TestEchoOverUDP(t *testing.T) {
	st := newMemStore()
	srv, addr := startServer(t, st)
	c := rawConn(t, addr)
	exchange(t, c, echoRequest(0x01020304), time.Second)
	reply := exchange(t, c, registrationPacket(-5), time.Second)
	ch, echo, hasEcho, err := valve.ParseChallengeResponseEcho(reply)
	if err != nil || !hasEcho || echo != 0x01020304 {
		t.Fatalf("reply %x", reply)
	}
	registerRaw(t, c, st, ch)
	if s := settledStats(t, srv, 2); s.BadChallenges != 1 || s.Challenges != 1 || s.Registrations != 1 {
		t.Fatalf("stats %+v", s)
	}
}

// levelHandler records the level of each message.
type levelHandler struct {
	mu   sync.Mutex
	recs []struct {
		msg   string
		level slog.Level
	}
}

func (h *levelHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *levelHandler) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h *levelHandler) WithGroup(string) slog.Handler            { return h }
func (h *levelHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recs = append(h.recs, struct {
		msg   string
		level slog.Level
	}{r.Message, r.Level})
	return nil
}

func (h *levelHandler) levels(msg string) []slog.Level {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []slog.Level
	for _, r := range h.recs {
		if r.msg == msg {
			out = append(out, r.level)
		}
	}
	return out
}

func TestLogLevels(t *testing.T) {
	h := &levelHandler{}
	s := New(newMemStore(), WithLogger(slog.New(h)))
	ctx := context.Background()
	register := func() {
		ch, err := valve.ParseChallengeResponse(s.handle(ctx, echoFrom, valve.MarshalChallengeRequest()))
		if err != nil {
			t.Fatal(err)
		}
		s.handle(ctx, echoFrom, registrationPacket(ch))
	}
	s.handle(ctx, echoFrom, valve.MarshalQuit()) // not listed
	register()
	register()
	s.handle(ctx, echoFrom, valve.MarshalQuit()) // listed
	check := func(msg string, want ...slog.Level) {
		t.Helper()
		got := h.levels(msg)
		if len(got) != len(want) {
			t.Fatalf("%q levels %v, want %v", msg, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%q levels %v, want %v", msg, got, want)
			}
		}
	}
	check("server registered", slog.LevelInfo)
	check("server refreshed", slog.LevelDebug)
	check("server quit", slog.LevelDebug, slog.LevelInfo)
}
