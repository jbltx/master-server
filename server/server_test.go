package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jbltx/master-server/client"
	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/store/memory"
	"github.com/jbltx/master-server/valve"
)

var testLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

func newMemStore() *memory.Store {
	return memory.New(store.Options{HeartbeatExpiration: time.Minute, ChallengeExpiration: time.Minute})
}

// start runs a server on a loopback socket and stops it at test cleanup,
// asserting that Serve returns nil. Rate limits are off unless opts turn
// them on.
func start(t *testing.T, st store.Store, opts ...Option) string {
	t.Helper()
	_, addr := startServer(t, st, opts...)
	return addr
}

// startServer is start that also returns the Server.
func startServer(t *testing.T, st store.Store, opts ...Option) (*Server, string) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	opts = append([]Option{WithLogger(testLogger), WithRateLimit(0, 0), WithGlobalRateLimit(0)}, opts...)
	srv := New(st, opts...)
	go func() { done <- srv.Serve(ctx, conn) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve returned %v", err)
			}
		case <-time.After(time.Second):
			t.Error("Serve did not return within a second")
		}
	})
	return srv, conn.LocalAddr().String()
}

func dial(t *testing.T, addr string) *client.Client {
	t.Helper()
	c, err := client.Dial(addr, client.WithTimeout(500*time.Millisecond), client.WithRetries(2))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func rawConn(t *testing.T, addr string) *net.UDPConn {
	t.Helper()
	ra, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.DialUDP("udp4", nil, ra)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// exchange sends req and returns the reply, or nil when none arrives within wait.
func exchange(t *testing.T, c *net.UDPConn, req []byte, wait time.Duration) []byte {
	t.Helper()
	if _, err := c.Write(req); err != nil {
		t.Fatal(err)
	}
	return readReply(t, c, wait)
}

func readReply(t *testing.T, c *net.UDPConn, wait time.Duration) []byte {
	t.Helper()
	buf := make([]byte, 4096)
	c.SetReadDeadline(time.Now().Add(wait))
	n, err := c.Read(buf)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil
		}
		t.Fatal(err)
	}
	return buf[:n]
}

func localEndpoint(t *testing.T, a net.Addr) valve.Endpoint {
	t.Helper()
	e, err := valve.EndpointFromUDPAddr(a.(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func baseInfo() valve.ServerInfo {
	return valve.ServerInfo{Protocol: 7, Players: 1, Max: 10, GameDir: "cstrike", Map: "de_dust", OS: valve.Linux, Region: valve.RegionEurope, Secure: true, Version: "1.0", Product: "cstrike"}
}

// eventually retries fn until it returns true or a second passes.
func eventually(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func listed(t *testing.T, st store.Store) []valve.Endpoint {
	t.Helper()
	srvs, err := st.ListServers(context.Background(), valve.Endpoint{}, 1000, nil)
	if err != nil {
		t.Fatal(err)
	}
	var eps []valve.Endpoint
	for _, s := range srvs {
		eps = append(eps, s.Endpoint)
	}
	return eps
}

func register(t *testing.T, c *client.Client, st store.Store, info valve.ServerInfo) valve.Endpoint {
	t.Helper()
	if err := c.Register(context.Background(), info); err != nil {
		t.Fatal(err)
	}
	ep := localEndpoint(t, c.LocalAddr())
	eventually(t, "registration of "+ep.String(), func() bool {
		for _, e := range listed(t, st) {
			if e == ep {
				return true
			}
		}
		return false
	})
	return ep
}

func TestRegisterThenList(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	gs := dial(t, addr)
	ep := register(t, gs, st, baseInfo())
	if ep.IP != [4]byte{127, 0, 0, 1} {
		t.Fatalf("local endpoint %v", ep)
	}
	got, err := dial(t, addr).List(context.Background(), valve.RegionAll, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != ep {
		t.Fatalf("List = %v, want [%v]", got, ep)
	}
}

func TestSeveralServersAscending(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	var eps []valve.Endpoint
	for range 4 {
		eps = append(eps, register(t, dial(t, addr), st, baseInfo()))
	}
	got, err := dial(t, addr).List(context.Background(), valve.RegionAll, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(eps) {
		t.Fatalf("List = %v, want %d servers", got, len(eps))
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].Key() >= got[i].Key() {
			t.Fatalf("not ascending: %v", got)
		}
	}
	want := map[valve.Endpoint]bool{}
	for _, e := range eps {
		want[e] = true
	}
	for _, e := range got {
		if !want[e] {
			t.Fatalf("unexpected %v in %v", e, got)
		}
	}
}

// rawList pages through the list with a raw socket and returns every endpoint and the number of requests.
func rawList(t *testing.T, addr string, region valve.Region, filter string) ([]valve.Endpoint, int) {
	t.Helper()
	c := rawConn(t, addr)
	var all []valve.Endpoint
	var seed valve.Endpoint
	for req := 1; req <= 20; req++ {
		reply := exchange(t, c, valve.ListRequest{Region: region, Seed: seed, Filter: filter}.Marshal(), time.Second)
		if reply == nil {
			t.Fatalf("no reply to list request %d", req)
		}
		eps, final, err := valve.ParseListResponse(reply)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, eps...)
		if final {
			return all, req
		}
		if len(eps) == 0 {
			t.Fatalf("empty non-final page %d", req)
		}
		seed = eps[len(eps)-1]
	}
	t.Fatal("list did not end")
	return nil, 0
}

func seedServers(t testing.TB, st store.Store, n int) []valve.Endpoint {
	t.Helper()
	var eps []valve.Endpoint
	for i := range n {
		ep := valve.Endpoint{IP: [4]byte{10, 0, 0, byte(i + 1)}, Port: 27015}
		if _, err := st.UpsertServer(context.Background(), ep, baseInfo()); err != nil {
			t.Fatal(err)
		}
		eps = append(eps, ep)
	}
	return eps
}

func TestPaging(t *testing.T) {
	for _, tc := range []struct{ servers, requests int }{{5, 3}, {4, 2}, {2, 1}, {0, 1}} {
		st := newMemStore()
		want := seedServers(t, st, tc.servers)
		addr := start(t, st, WithPageSize(2))
		got, reqs := rawList(t, addr, valve.RegionAll, "")
		if reqs != tc.requests {
			t.Errorf("%d servers: %d requests, want %d", tc.servers, reqs, tc.requests)
		}
		if len(got) != len(want) {
			t.Fatalf("%d servers: got %v", tc.servers, got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%d servers: got %v, want %v", tc.servers, got, want)
			}
		}
	}
}

func TestRegionAndFilter(t *testing.T) {
	st := newMemStore()
	ctx := context.Background()
	eu := valve.Endpoint{IP: [4]byte{10, 0, 0, 1}, Port: 1}
	asiaDust := valve.Endpoint{IP: [4]byte{10, 0, 0, 2}, Port: 1}
	euFull := valve.Endpoint{IP: [4]byte{10, 0, 0, 3}, Port: 1}
	winTf := valve.Endpoint{IP: [4]byte{10, 0, 0, 4}, Port: 1}
	i1 := baseInfo()
	i2 := baseInfo()
	i2.Region = valve.RegionAsia
	i2.Secure = false
	i2.Players = 0
	i3 := baseInfo()
	i3.Players = 10
	i3.Map = "de_nuke"
	i4 := baseInfo()
	i4.OS = valve.Windows
	i4.GameDir = "tf"
	for ep, info := range map[valve.Endpoint]valve.ServerInfo{eu: i1, asiaDust: i2, euFull: i3, winTf: i4} {
		if _, err := st.UpsertServer(ctx, ep, info); err != nil {
			t.Fatal(err)
		}
	}
	addr := start(t, st)
	for _, tc := range []struct {
		region valve.Region
		filter string
		want   []valve.Endpoint
	}{
		{valve.RegionAll, "", []valve.Endpoint{eu, asiaDust, euFull, winTf}},
		{valve.RegionEurope, "", []valve.Endpoint{eu, euFull, winTf}},
		{valve.RegionAsia, "", []valve.Endpoint{asiaDust}},
		{valve.RegionAll, `\gamedir\tf`, []valve.Endpoint{winTf}},
		{valve.RegionAll, `\map\de_nuke`, []valve.Endpoint{euFull}},
		{valve.RegionAll, `\secure\1`, []valve.Endpoint{eu, euFull, winTf}},
		{valve.RegionAll, `\linux\1`, []valve.Endpoint{eu, asiaDust, euFull}},
		{valve.RegionAll, `\empty\1`, []valve.Endpoint{eu, euFull, winTf}},
		{valve.RegionAll, `\full\1`, []valve.Endpoint{eu, asiaDust, winTf}},
		{valve.RegionEurope, `\gamedir\cstrike\full\1`, []valve.Endpoint{eu}},
	} {
		got, _ := rawList(t, addr, tc.region, tc.filter)
		if len(got) != len(tc.want) {
			t.Errorf("region %d filter %q: got %v, want %v", tc.region, tc.filter, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("region %d filter %q: got %v, want %v", tc.region, tc.filter, got, tc.want)
				break
			}
		}
	}
}

func challengeOf(t *testing.T, reply []byte) int32 {
	t.Helper()
	if reply == nil {
		t.Fatal("no challenge reply")
	}
	n, err := valve.ParseChallengeResponse(reply)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func registrationPacket(challenge int32) []byte {
	info := baseInfo()
	info.Challenge = challenge
	return info.MarshalRegistration()
}

// registerRaw sends a registration with challenge and waits until ep is listed.
func registerRaw(t *testing.T, c *net.UDPConn, st store.Store, challenge int32) {
	t.Helper()
	if reply := exchange(t, c, registrationPacket(challenge), 100*time.Millisecond); reply != nil {
		t.Fatalf("unexpected reply to a valid registration: %x", reply)
	}
	ep := localEndpoint(t, c.LocalAddr())
	eventually(t, "registration", func() bool {
		l := listed(t, st)
		return len(l) == 1 && l[0] == ep
	})
}

func TestRegistrationWrongChallenge(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	c := rawConn(t, addr)
	first := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
	again := challengeOf(t, exchange(t, c, registrationPacket(first+1), time.Second))
	if again != first {
		t.Fatalf("wrong registration got challenge %d, want the pending %d", again, first)
	}
	if l := listed(t, st); len(l) != 0 {
		t.Fatalf("listed after wrong challenge: %v", l)
	}
	registerRaw(t, c, st, first)
}

func TestRegistrationNoPendingChallenge(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	c := rawConn(t, addr)
	fresh := challengeOf(t, exchange(t, c, registrationPacket(1234), time.Second))
	if l := listed(t, st); len(l) != 0 {
		t.Fatalf("listed without challenge: %v", l)
	}
	registerRaw(t, c, st, fresh)
}

func TestChallengeSingleUse(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	c := rawConn(t, addr)
	ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
	registerRaw(t, c, st, ch)
	if _, err := st.DeleteServer(context.Background(), localEndpoint(t, c.LocalAddr())); err != nil {
		t.Fatal(err)
	}
	// Reusing the consumed challenge yields a fresh one and no registration.
	challengeOf(t, exchange(t, c, registrationPacket(ch), time.Second))
	if l := listed(t, st); len(l) != 0 {
		t.Fatalf("listed with a reused challenge: %v", l)
	}
}

func TestHeartbeat(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	gs := dial(t, addr)
	ep := register(t, gs, st, baseInfo())
	info := baseInfo()
	info.Map = "de_inferno"
	if err := gs.Register(context.Background(), info); err != nil {
		t.Fatal(err)
	}
	eventually(t, "refresh", func() bool {
		srvs, err := st.ListServers(context.Background(), valve.Endpoint{}, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(srvs) == 1 && srvs[0].Endpoint == ep && srvs[0].Info.Map == "de_inferno"
	})
}

// listWorks asserts the server still answers a valid list request on c.
func listWorks(t *testing.T, c *net.UDPConn) {
	t.Helper()
	reply := exchange(t, c, valve.ListRequest{Region: valve.RegionAll}.Marshal(), time.Second)
	if _, _, err := valve.ParseListResponse(reply); err != nil {
		t.Fatalf("server no longer answers lists: %v", err)
	}
}

func TestQuit(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	for _, quit := range [][]byte{{0x62, 0x0A}, {0x62, 0x0A, 0x00}} {
		c := rawConn(t, addr)
		ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
		registerRaw(t, c, st, ch)
		if reply := exchange(t, c, quit, 50*time.Millisecond); reply != nil {
			t.Fatalf("reply to quit: %x", reply)
		}
		eventually(t, "quit", func() bool { return len(listed(t, st)) == 0 })
	}

	// A quit from an unknown endpoint is harmless.
	c := rawConn(t, addr)
	if reply := exchange(t, c, valve.MarshalQuit(), 50*time.Millisecond); reply != nil {
		t.Fatalf("reply to quit: %x", reply)
	}
	listWorks(t, c)

	// A 0x62 packet that is not a quit removes nothing.
	ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
	registerRaw(t, c, st, ch)
	for _, p := range [][]byte{{0x62}, {0x62, 0x0A, 0x01}, {0x62, 0x0B}, {0x62, 0x0A, 0x00, 0x00}} {
		if _, err := c.Write(p); err != nil {
			t.Fatal(err)
		}
	}
	// Packets from one socket are handled in order, so this reply follows them.
	listWorks(t, c)
	if l := listed(t, st); len(l) != 1 {
		t.Fatalf("non-quit packet removed the server: %v", l)
	}
}

func TestMalformed(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	c := rawConn(t, addr)
	bigList := bytes.Repeat([]byte{0x31}, 5000)
	bigReg := append([]byte{0x30, 0x0A}, bytes.Repeat([]byte(`\k\v`), 1250)...)
	for name, p := range map[string][]byte{
		"empty":          {},
		"list byte":      {0x31},
		"garbage seed":   append([]byte{0x31, 0xFF}, []byte("not-an-endpoint\x00\x00")...),
		"reg byte":       {0x30},
		"reg garbage":    {0x30, 0x0A, 0xFF, 0x00, 'x', '\\'},
		"unknown":        {0x99, 1, 2, 3},
		"big list":       bigList,
		"big register":   bigReg,
		"two bytes":      {0x31, 0x03},
		"challenge+junk": {0x71, 0xFF, 0xFF},
	} {
		if _, err := c.Write(p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// Drain any reply (a challenge request with junk legitimately gets one).
		for readReply(t, c, 30*time.Millisecond) != nil {
		}
		listWorks(t, c)
	}
	if l := listed(t, st); len(l) != 0 {
		t.Fatalf("malformed input registered servers: %v", l)
	}
}

// failingStore fails every call while fail is set and delegates otherwise.
type failingStore struct {
	store.Store
	fail atomic.Bool
}

var errBroken = errors.New("store broken")

func (f *failingStore) PutChallenge(ctx context.Context, ep valve.Endpoint, c int32) error {
	if f.fail.Load() {
		return errBroken
	}
	return f.Store.PutChallenge(ctx, ep, c)
}

func (f *failingStore) TakeChallenge(ctx context.Context, ep valve.Endpoint) (int32, bool, error) {
	if f.fail.Load() {
		return 0, false, errBroken
	}
	return f.Store.TakeChallenge(ctx, ep)
}

func (f *failingStore) UpsertServer(ctx context.Context, ep valve.Endpoint, info valve.ServerInfo) (bool, error) {
	if f.fail.Load() {
		return false, errBroken
	}
	return f.Store.UpsertServer(ctx, ep, info)
}

func (f *failingStore) DeleteServer(ctx context.Context, ep valve.Endpoint) (bool, error) {
	if f.fail.Load() {
		return false, errBroken
	}
	return f.Store.DeleteServer(ctx, ep)
}

func (f *failingStore) ListServers(ctx context.Context, after valve.Endpoint, limit int, match func(store.Server) bool) ([]store.Server, error) {
	if f.fail.Load() {
		return nil, errBroken
	}
	return f.Store.ListServers(ctx, after, limit, match)
}

func TestStoreErrors(t *testing.T) {
	fs := &failingStore{Store: newMemStore()}
	fs.fail.Store(true)
	addr := start(t, fs)
	c := rawConn(t, addr)
	for _, p := range [][]byte{
		valve.ListRequest{Region: valve.RegionAll}.Marshal(),
		valve.MarshalChallengeRequest(),
		registrationPacket(1),
		valve.MarshalQuit(),
	} {
		if reply := exchange(t, c, p, 100*time.Millisecond); reply != nil {
			t.Fatalf("reply %x while the store fails", reply)
		}
	}
	fs.fail.Store(false)
	listWorks(t, c)
	ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
	registerRaw(t, c, fs, ch)
}

func TestShutdown(t *testing.T) {
	before := runtime.NumGoroutine()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- New(newMemStore(), WithLogger(testLogger), WithWorkers(4)).Serve(ctx, conn) }()

	c := rawConn(t, conn.LocalAddr().String())
	listWorks(t, c)
	c.Close()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Serve did not return within a second")
	}
	if _, _, err := conn.ReadFromUDP(make([]byte, 1)); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("socket not closed: %v", err)
	}
	eventually(t, "goroutines to exit", func() bool { return runtime.NumGoroutine() <= before })
}

func TestServeReturnsReadError(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	err = New(newMemStore(), WithLogger(testLogger)).Serve(context.Background(), conn)
	if !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Serve on a closed socket returned %v, want net.ErrClosed", err)
	}
}

func TestServeSurvivesTransientReadErrors(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	var failures atomic.Int32
	s := New(newMemStore(), WithLogger(testLogger))
	s.readFrom = func(conn *net.UDPConn, buf []byte) (int, *net.UDPAddr, error) {
		if failures.Add(1) <= 4 {
			return 0, nil, errors.New("connection reset by peer")
		}
		return conn.ReadFromUDP(buf)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, conn) }()
	c := rawConn(t, conn.LocalAddr().String())
	listWorks(t, c)
	listWorks(t, c)
	if n := failures.Load(); n < 5 {
		t.Fatalf("injected reader called %d times", n)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Serve did not return within a second")
	}
}

func TestPerSenderOrdering(t *testing.T) {
	st := newMemStore()
	addr := start(t, st)
	c := rawConn(t, addr)
	for i := range 300 {
		ch := challengeOf(t, exchange(t, c, valve.MarshalChallengeRequest(), time.Second))
		for _, p := range [][]byte{registrationPacket(ch), valve.MarshalQuit(), valve.ListRequest{Region: valve.RegionAll}.Marshal()} {
			if _, err := c.Write(p); err != nil {
				t.Fatal(err)
			}
		}
		reply := readReply(t, c, time.Second)
		eps, final, err := valve.ParseListResponse(reply)
		if err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
		if len(eps) != 0 || !final {
			t.Fatalf("iteration %d: still listed after quit: %v", i, eps)
		}
	}
}

func TestOptions(t *testing.T) {
	s := New(newMemStore(), WithPageSize(0), WithWorkers(-3), WithRequestTimeout(0), WithLogger(nil))
	if s.pageSize != 1 || s.workers != 1 || s.requestTimeout != defaultRequestTimeout || s.log == nil {
		t.Fatalf("bad clamping: %+v", s)
	}
	if s := New(newMemStore(), WithPageSize(10000)); s.pageSize != MaxPageSize {
		t.Fatalf("page size %d", s.pageSize)
	}
	if n := len(valve.MarshalListResponse(make([]valve.Endpoint, MaxPageSize), true)); n > 1400 {
		t.Fatalf("max page reply is %d bytes", n)
	}
}

func FuzzHandle(f *testing.F) {
	f.Add(valve.ListRequest{Region: valve.RegionAll, Seed: valve.Endpoint{IP: [4]byte{1, 2, 3, 4}, Port: 5}, Filter: `\gamedir\cstrike`}.Marshal())
	f.Add(valve.MarshalChallengeRequest())
	f.Add(valve.ChallengeRequest{HasEcho: true, Echo: 0xDEADBEEF}.Marshal())
	f.Add(valve.ListRequest{Region: valve.RegionAll, Filter: `\collapse_addr_hash\1`}.Marshal())
	f.Add(registrationPacket(42))
	f.Add(valve.MarshalQuit())
	f.Add([]byte{})
	st := newMemStore()
	seedServers(f, st, 30)
	s := New(st, WithLogger(testLogger), WithPageSize(4))
	from := valve.Endpoint{IP: [4]byte{127, 0, 0, 1}, Port: 27015}
	f.Fuzz(func(t *testing.T, packet []byte) {
		ctx := context.Background()
		// Make challenge 42 pending so valid registrations reach UpsertServer.
		if err := st.PutChallenge(ctx, from, 42); err != nil {
			t.Fatal(err)
		}
		s.handle(ctx, from, packet)
	})
}
