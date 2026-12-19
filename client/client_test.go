package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbltx/master-server/valve"
)

// fakeMaster answers each datagram with whatever handle returns (nil means no reply).
type fakeMaster struct {
	conn   *net.UDPConn
	handle func(req []byte) []byte
	mu     sync.Mutex
	reqs   [][]byte
	from   []*net.UDPAddr
	done   chan struct{}
	copies int           // how many times each reply is sent; 0 means 1
	sent   chan struct{} // if set, receives once all copies of a reply are sent

}

func newFake(t *testing.T, handle func(req []byte) []byte) *fakeMaster {
	t.Helper()
	return newFakeCopies(t, 1, nil, handle)
}

func newFakeCopies(t *testing.T, copies int, sent chan struct{}, handle func(req []byte) []byte) *fakeMaster {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeMaster{conn: conn, handle: handle, copies: copies, sent: sent, done: make(chan struct{})}
	go f.serve()
	t.Cleanup(func() { conn.Close(); <-f.done })
	return f
}

func (f *fakeMaster) serve() {
	defer close(f.done)
	buf := make([]byte, 65535)
	for {
		n, from, err := f.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		req := append([]byte(nil), buf[:n]...)
		f.mu.Lock()
		f.reqs = append(f.reqs, req)
		f.from = append(f.from, from)
		f.mu.Unlock()
		if reply := f.handle(req); reply != nil {
			for k := 0; k < max(f.copies, 1); k++ {
				_, _ = f.conn.WriteToUDP(reply, from)
			}
			if f.sent != nil {
				f.sent <- struct{}{}
			}
		}
	}
}

func (f *fakeMaster) requests() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.reqs...)
}

// waitRequests waits until the fake has seen n requests, for packets that get no reply.
func (f *fakeMaster) waitRequests(t *testing.T, n int) [][]byte {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if r := f.requests(); len(r) >= n {
			return r
		}
	}
	t.Fatalf("fake saw %d requests, want %d", len(f.requests()), n)
	return nil
}

func dial(t *testing.T, f *fakeMaster, opts ...Option) *Client {
	t.Helper()
	c, err := Dial(f.conn.LocalAddr().String(), opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func ep(s string) valve.Endpoint {
	e, err := valve.ParseEndpoint(s)
	if err != nil {
		panic(err)
	}
	return e
}

func mustListReq(t *testing.T, b []byte) valve.ListRequest {
	t.Helper()
	r, err := valve.ParseListRequest(b)
	if err != nil {
		t.Errorf("bad list request %q: %v", b, err)
	}
	return r
}

func TestListSinglePage(t *testing.T) {
	want := []valve.Endpoint{ep("1.2.3.4:27015"), ep("5.6.7.8:27016")}
	f := newFake(t, func([]byte) []byte { return valve.MarshalListResponse(want, true) })
	c := dial(t, f)
	got, err := c.List(context.Background(), valve.RegionEurope, `\gamedir\cstrike\map\de_dust`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v, want %v", got, want)
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("fake saw %d requests", len(reqs))
	}
	r := mustListReq(t, reqs[0])
	if r.Region != valve.RegionEurope || r.Filter != `\gamedir\cstrike\map\de_dust` || !r.Seed.IsZero() {
		t.Fatalf("request arrived as %+v", r)
	}
	if !bytes.HasSuffix(reqs[0], []byte{0}) {
		t.Fatalf("request lacks terminator: %q", reqs[0])
	}
}

func TestListThreePages(t *testing.T) {
	pages := [][]valve.Endpoint{
		{ep("10.0.0.1:1"), ep("10.0.0.2:2")},
		{ep("10.0.0.3:3")},
		{ep("10.0.0.4:4"), ep("10.0.0.5:5")},
	}
	var mu sync.Mutex
	i := 0
	f := newFake(t, func([]byte) []byte {
		mu.Lock()
		defer mu.Unlock()
		p := pages[i]
		i++
		return valve.MarshalListResponse(p, i == len(pages))
	})
	c := dial(t, f)
	got, err := c.List(context.Background(), valve.RegionAll, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("got %v", got)
	}
	reqs := f.requests()
	if len(reqs) != 3 {
		t.Fatalf("fake saw %d requests", len(reqs))
	}
	wantSeeds := []valve.Endpoint{{}, ep("10.0.0.2:2"), ep("10.0.0.3:3")}
	for k, b := range reqs {
		if r := mustListReq(t, b); r.Seed != wantSeeds[k] {
			t.Errorf("request %d seed %v, want %v", k, r.Seed, wantSeeds[k])
		}
	}
}

func TestListEmptyNonFinal(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return valve.MarshalListResponse(nil, false) })
	if _, err := dial(t, f).List(context.Background(), valve.RegionAll, ""); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("err = %v", err)
	}
}

func TestListNoAdvance(t *testing.T) {
	stuck := ep("9.9.9.9:9")
	f := newFake(t, func([]byte) []byte { return valve.MarshalListResponse([]valve.Endpoint{stuck}, false) })
	_, err := dial(t, f).List(context.Background(), valve.RegionAll, "")
	if err == nil || !strings.Contains(err.Error(), "advance") {
		t.Fatalf("err = %v", err)
	}
	if n := len(f.requests()); n != 2 {
		t.Fatalf("fake saw %d requests, want 2", n)
	}
}

func TestListMalformed(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return []byte{0xFF, 0xFF, 0xFF, 0xFF, 0x00, 0x0A} })
	if _, err := dial(t, f).List(context.Background(), valve.RegionAll, ""); err == nil || !strings.Contains(err.Error(), "header") {
		t.Fatalf("err = %v", err)
	}
}

func TestTimeoutRetries(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	c := dial(t, f, WithTimeout(50*time.Millisecond), WithRetries(2))
	_, err := c.List(context.Background(), valve.RegionAll, "")
	if !errors.Is(err, ErrTimeout) || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if n := len(f.waitRequests(t, 3)); n != 3 {
		t.Fatalf("fake saw %d requests, want 3", n)
	}
}

func TestContextCancel(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	c := dial(t, f, WithTimeout(10*time.Second))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := c.Challenge(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("cancel took %v", d)
	}
}

func TestContextDeadline(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	c := dial(t, f, WithTimeout(10*time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Challenge(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestChallenge(t *testing.T) {
	f := newFake(t, func(req []byte) []byte {
		if bytes.Equal(req, valve.MarshalChallengeRequest()) {
			return valve.MarshalChallengeResponse(-123456)
		}
		return nil
	})
	got, err := dial(t, f).Challenge(context.Background())
	if err != nil || got != -123456 {
		t.Fatalf("got %d, %v", got, err)
	}
}

func TestRegister(t *testing.T) {
	const issued int32 = 987654321
	f := newFake(t, func(req []byte) []byte {
		if bytes.Equal(req, valve.MarshalChallengeRequest()) {
			return valve.MarshalChallengeResponse(issued)
		}
		return nil
	})
	c := dial(t, f)
	info := sampleServer
	info.Challenge = 1
	info.Secure = true
	if err := c.Register(context.Background(), info); err != nil {
		t.Fatal(err)
	}
	reqs := f.waitRequests(t, 2)
	got, err := valve.ParseRegistration(reqs[1])
	if err != nil {
		t.Fatal(err)
	}
	want := info
	want.Challenge = issued
	if got != want {
		t.Fatalf("registration %+v, want %+v", got, want)
	}
	f.mu.Lock()
	from := f.from[1].String()
	f.mu.Unlock()
	if from != c.LocalAddr().String() {
		t.Fatalf("registration from %s, client is %s", from, c.LocalAddr())
	}
}

func TestQuit(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	if err := dial(t, f).Quit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := f.waitRequests(t, 1); !valve.IsQuit(r[0]) {
		t.Fatalf("quit sent %x", r[0])
	}
}

func TestRunREPL(t *testing.T) {
	servers := []valve.Endpoint{ep("1.1.1.1:1000"), ep("2.2.2.2:2000")}
	f := newFake(t, func(req []byte) []byte {
		switch {
		case req[0] == valve.RequestServerListHeader:
			return valve.MarshalListResponse(servers, true)
		case bytes.Equal(req, valve.MarshalChallengeRequest()):
			return valve.MarshalChallengeResponse(42)
		}
		return nil
	})
	c := dial(t, f)
	in := "list \\gamedir\\cstrike\nJOIN\nbogus\nhelp\nquit\nSTOP\nLIST\n"
	var out bytes.Buffer
	if err := RunREPL(context.Background(), c, strings.NewReader(in), &out); !errors.Is(err, ErrCommandFailed) {
		t.Fatalf("got %v, want ErrCommandFailed (bogus is unknown)", err)
	}
	s := out.String()
	for _, want := range []string{"1.1.1.1:1000\n2.2.2.2:2000\n2 servers\n", "registered ", "unknown command \"bogus\"", "STOP", "quit sent"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
	if strings.Count(s, ">> ") != 6 {
		t.Errorf("want 6 prompts (nothing after STOP):\n%s", s)
	}
	reqs := f.waitRequests(t, 4)
	if r := mustListReq(t, reqs[0]); r.Filter != `\gamedir\cstrike` || r.Region != valve.RegionAll {
		t.Errorf("LIST sent %+v", r)
	}
	if info, err := valve.ParseRegistration(reqs[2]); err != nil || info.Challenge != 42 || info.Map != "de_dust" {
		t.Errorf("JOIN sent %+v, %v", info, err)
	}
	if !valve.IsQuit(reqs[3]) {
		t.Errorf("QUIT sent %x", reqs[3])
	}
}

func TestRunREPLEOFAndErrors(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	c := dial(t, f, WithTimeout(20*time.Millisecond), WithRetries(0))
	var out bytes.Buffer
	if err := RunREPL(context.Background(), c, strings.NewReader("join\n\nlist"), &out); !errors.Is(err, ErrCommandFailed) {
		t.Fatalf("got %v, want ErrCommandFailed", err)
	}
	if n := strings.Count(out.String(), "error:"); n != 2 {
		t.Fatalf("want 2 errors, output:\n%s", out.String())
	}
	if n := strings.Count(out.String(), ">> "); n != 4 {
		t.Fatalf("want 4 prompts, output:\n%s", out.String())
	}
}

func TestListDuplicateReplies(t *testing.T) {
	pages := [][]valve.Endpoint{
		{ep("10.0.0.1:1"), ep("10.0.0.2:2")},
		{ep("10.0.0.3:3")},
		{ep("10.0.0.4:4")},
	}
	sent := make(chan struct{}, len(pages))
	i := 0
	f := newFakeCopies(t, 2, sent, func([]byte) []byte {
		p := valve.MarshalListResponse(pages[i], i == len(pages)-1)
		i++
		return p
	})
	c := dial(t, f)
	// Before each drain after the first, wait until both copies of the
	// previous reply have been sent, so the duplicate is queued.
	drains := 0
	testHookBeforeDrain = func() {
		if drains > 0 {
			<-sent
		}
		drains++
	}
	t.Cleanup(func() { testHookBeforeDrain = nil })
	got, err := c.List(context.Background(), valve.RegionAll, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []valve.Endpoint{ep("10.0.0.1:1"), ep("10.0.0.2:2"), ep("10.0.0.3:3"), ep("10.0.0.4:4")}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k := range want {
		if got[k] != want[k] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestCancelThenFreshCall(t *testing.T) {
	f := newFake(t, func(req []byte) []byte {
		if bytes.Equal(req, valve.MarshalChallengeRequest()) {
			return valve.MarshalChallengeResponse(7)
		}
		return nil
	})
	c := dial(t, f, WithTimeout(time.Second))
	for k := 0; k < 300; k++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _ = c.Challenge(ctx)
		ctx2, cancel2 := context.WithCancel(context.Background())
		go cancel2() // cancels concurrently with the read in some iterations
		_, _ = c.Challenge(ctx2)
		if n, err := c.Challenge(context.Background()); err != nil || n != 7 {
			t.Fatalf("iteration %d: got %d, %v", k, n, err)
		}
	}
}

func TestRunREPLCancelAtPrompt(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	c := dial(t, f)
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	var out syncBuffer
	done := make(chan error, 1)
	go func() { done <- RunREPL(ctx, c, pr, &out) }()
	for !strings.Contains(out.String(), ">> ") {
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunREPL did not return after cancel")
	}
	if got := out.String(); got != ">> \n" {
		t.Fatalf("output %q", got)
	}
}

func TestRunREPLPipedScriptInOrder(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	c := dial(t, f)
	var out bytes.Buffer
	in := "help\n\nhelp\nHELP\n"
	if err := RunREPL(context.Background(), c, strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	want := ">> " + replHelp + ">> >> " + replHelp + ">> " + replHelp + ">> \n"
	if out.String() != want {
		t.Fatalf("output %q, want %q", out.String(), want)
	}
}

func TestRunREPLFailures(t *testing.T) {
	f := newFake(t, func([]byte) []byte { return nil })
	c := dial(t, f, WithTimeout(20*time.Millisecond), WithRetries(0))
	for _, tc := range []struct {
		in   string
		want error
	}{
		{"list\nhelp\nSTOP\n", ErrCommandFailed},
		{"bogus\nhelp", ErrCommandFailed},
		{"help\n\nSTOP\n", nil},
		{"help\n", nil},
	} {
		var out bytes.Buffer
		if err := RunREPL(context.Background(), c, strings.NewReader(tc.in), &out); !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("%q: got %v, want %v", tc.in, err, tc.want)
		}
		if strings.Count(out.String(), replHelp) != 1 {
			t.Errorf("%q: later commands did not run:\n%s", tc.in, out.String())
		}
	}
}

// syncBuffer is a bytes.Buffer safe for concurrent use.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
