package status

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbltx/master-server/server"
	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/store/memory"
	"github.com/jbltx/master-server/valve"
)

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func newStore(t *testing.T) store.Store {
	t.Helper()
	st := memory.New(store.Options{HeartbeatExpiration: time.Hour, ChallengeExpiration: time.Minute})
	t.Cleanup(func() { _ = st.Close(context.Background()) })
	return st
}

func ep(i int) valve.Endpoint {
	return valve.Endpoint{IP: [4]byte{10, 0, 0, byte(i)}, Port: 27015}
}

func addServers(t *testing.T, st store.Store, n int) {
	t.Helper()
	// Insert in reverse to check the listing is in key order.
	for i := n; i >= 1; i-- {
		info := valve.ServerInfo{Name: fmt.Sprintf("srv%d", i), GameDir: "valve", Map: "crossfire",
			Players: int32(i), Max: 16, Bots: 1, Type: "d", OS: "l", Secure: true, Region: 3,
			Version: "1.1.2.7", Product: "valve", Tags: "a,b", AppID: 70}
		if _, err := st.UpsertServer(context.Background(), ep(i), info); err != nil {
			t.Fatal(err)
		}
	}
}

func newTest(t *testing.T, cfg Config) *Server {
	t.Helper()
	clock := t0
	s := New(cfg)
	s.now = func() time.Time { return clock }
	s.started = t0
	clock = t0.Add(90 * time.Second)
	return s
}

func do(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func getJSON(t *testing.T, s *Server) (statusJSON, map[string]any) {
	t.Helper()
	rec := do(t, s.Handler(), http.MethodGet, "/api/status")
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	var typed statusJSON
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &typed); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	return typed, raw
}

func TestJSON(t *testing.T) {
	st := newStore(t)
	addServers(t, st, 2)
	stats := server.Stats{Received: 1, RateLimited: 2, GlobalLimited: 3, QueueFull: 4, NotIPv4: 5,
		Malformed: 6, StoreErrors: 7, ListRequests: 8, Challenges: 9, Registrations: 10,
		Refreshes: 11, BadChallenges: 12, Quits: 13, Replies: 14}
	s := newTest(t, Config{Version: "v1.2.3", Store: st, Stats: func() server.Stats { return stats }})
	got, raw := getJSON(t, s)

	if got.Version != "v1.2.3" || got.StartedAt != "2026-01-02T03:04:05Z" || got.UptimeSeconds != 90 {
		t.Fatalf("header fields: %+v", got)
	}
	rawStats := raw["stats"].(map[string]any)
	if n := reflect.TypeFor[server.Stats]().NumField(); len(rawStats) != n {
		t.Fatalf("stats has %d keys, server.Stats has %d fields", len(rawStats), n)
	}
	want := map[string]float64{"received": 1, "rate_limited": 2, "global_limited": 3, "queue_full": 4,
		"not_ipv4": 5, "malformed": 6, "store_errors": 7, "list_requests": 8, "challenges": 9,
		"registrations": 10, "refreshes": 11, "bad_challenges": 12, "quits": 13, "replies": 14}
	for k, v := range want {
		if rawStats[k] != v {
			t.Errorf("stats[%q] = %v, want %v", k, rawStats[k], v)
		}
	}
	if got.Servers.Count != 2 || got.Servers.Truncated || len(got.Servers.List) != 2 {
		t.Fatalf("servers: %+v", got.Servers)
	}
	s1 := got.Servers.List[0]
	if s1.Endpoint != "10.0.0.1:27015" || got.Servers.List[1].Endpoint != "10.0.0.2:27015" {
		t.Fatalf("order: %+v", got.Servers.List)
	}
	wantS := serverJSON{Endpoint: "10.0.0.1:27015", Name: "srv1", GameDir: "valve", Map: "crossfire",
		Players: 1, Max: 16, Bots: 1, Type: "d", OS: "l", Secure: true, Region: 3, Version: "1.1.2.7",
		Product: "valve", Tags: "a,b", AppID: 70, LastHeartbeat: s1.LastHeartbeat}
	if s1 != wantS {
		t.Fatalf("server = %+v\nwant %+v", s1, wantS)
	}
	if _, err := time.Parse(time.RFC3339, s1.LastHeartbeat); err != nil {
		t.Fatal(err)
	}
	keys := raw["servers"].(map[string]any)["list"].([]any)[0].(map[string]any)
	for _, k := range []string{"endpoint", "name", "gamedir", "map", "players", "max", "bots", "type",
		"os", "secure", "password", "region", "version", "product", "tags", "app_id", "last_heartbeat"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("server key %q missing", k)
		}
	}
}

func TestTruncation(t *testing.T) {
	for _, tc := range []struct {
		n, max, page int
		count        int
		truncated    bool
	}{
		{5, 3, 250, 3, true},
		{3, 3, 250, 3, false},
		{7, 10, 2, 7, false},
		{7, 6, 2, 6, true},
		{6, 6, 2, 6, false},
		{6, 6, 3, 6, false},
		{7, 6, 3, 6, true},
	} {
		st := newStore(t)
		addServers(t, st, tc.n)
		s := newTest(t, Config{Store: st, MaxServers: tc.max})
		s.pageSize = tc.page
		got, _ := getJSON(t, s)
		if got.Servers.Count != tc.count || got.Servers.Truncated != tc.truncated || len(got.Servers.List) != tc.count {
			t.Errorf("%+v: count %d truncated %v", tc, got.Servers.Count, got.Servers.Truncated)
		}
		for i, sv := range got.Servers.List {
			if sv.Endpoint != ep(i+1).String() {
				t.Errorf("%+v: list[%d] = %s", tc, i, sv.Endpoint)
			}
		}
	}
}

func TestHTMLEscaping(t *testing.T) {
	st := newStore(t)
	mapName := "<script>alert(1)</script>"
	name := `"><img src=x onerror=alert(1)>`
	gamedir := "a&b'c"
	info := valve.ServerInfo{Name: name, Map: mapName, GameDir: gamedir, Tags: "<b>", Version: "<i>"}
	if _, err := st.UpsertServer(context.Background(), ep(1), info); err != nil {
		t.Fatal(err)
	}
	s := newTest(t, Config{Store: st})
	rec := do(t, s.Handler(), http.MethodGet, "/")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("code %d ct %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, bad := range []string{"<script>alert(1)</script>", "<img src=x", "<b>", "<i>"} {
		if strings.Contains(body, bad) {
			t.Errorf("body contains %q", bad)
		}
	}
	for _, good := range []string{"&lt;script&gt;alert(1)&lt;/script&gt;", "&#34;&gt;&lt;img src=x onerror=alert(1)&gt;", "a&amp;b&#39;c"} {
		if !strings.Contains(body, good) {
			t.Errorf("body lacks %q", good)
		}
	}
	got, _ := getJSON(t, s)
	sv := got.Servers.List[0]
	if sv.Map != mapName || sv.Name != name || sv.GameDir != gamedir || sv.Tags != "<b>" || sv.Version != "<i>" {
		t.Fatalf("json round trip: %+v", sv)
	}
}

func checkSecurityHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for k, v := range securityHeaders {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasSuffix(ct, "charset=utf-8") {
		t.Errorf("content type %q", ct)
	}
}

func TestMethodsPathsHeaders(t *testing.T) {
	s := newTest(t, Config{Store: newStore(t)})
	h := s.Handler()
	for _, path := range []string{"/", "/api/status"} {
		rec := do(t, h, http.MethodGet, path)
		if rec.Code != 200 {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
		checkSecurityHeaders(t, rec)
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			rec := do(t, h, m, path)
			if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s: %d allow %q", m, path, rec.Code, rec.Header().Get("Allow"))
			}
			checkSecurityHeaders(t, rec)
		}
		rec = do(t, h, http.MethodHead, path)
		if rec.Code != 200 || rec.Body.Len() != 0 {
			t.Errorf("HEAD %s: %d, %d body bytes", path, rec.Code, rec.Body.Len())
		}
		checkSecurityHeaders(t, rec)
	}
	for _, path := range []string{"/nope", "/api/status/", "/api", "/index.html"} {
		rec := do(t, h, http.MethodGet, path)
		if rec.Code != 404 {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
		checkSecurityHeaders(t, rec)
	}
}

type failStore struct{ store.Store }

func (failStore) ListServers(context.Context, valve.Endpoint, int, func(store.Server) bool) ([]store.Server, error) {
	return nil, errors.New("secret-db-detail")
}

func TestStoreFailure(t *testing.T) {
	for _, path := range []string{"/", "/api/status"} {
		var logs bytes.Buffer
		lg := slog.New(slog.NewTextHandler(&logs, nil))
		s := newTest(t, Config{Store: failStore{}, Logger: lg})
		rec := do(t, s.Handler(), http.MethodGet, path)
		if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Body.String())
		}
		checkSecurityHeaders(t, rec)
		lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
		if len(lines) != 1 || !strings.Contains(lines[0], "level=ERROR") || !strings.Contains(lines[0], "secret-db-detail") {
			t.Errorf("%s: logs %q", path, logs.String())
		}
	}
}

func TestDefaults(t *testing.T) {
	st := newStore(t)
	addServers(t, st, 2)
	s := New(Config{Store: st})
	if s.maxServers != DefaultMaxServers || s.log == nil {
		t.Fatal("defaults not applied")
	}
	got, raw := getJSON(t, s)
	if got.Servers.Count != 2 || got.Stats != (statsJSON{}) || len(raw["stats"].(map[string]any)) == 0 {
		t.Fatalf("%+v", got)
	}
	if rec := do(t, s.Handler(), http.MethodGet, "/"); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
}

func TestListenAndServe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	s := New(Config{Store: newStore(t), Logger: slog.New(slog.DiscardHandler)})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.ListenAndServe(ctx, addr) }()

	var resp *http.Response
	for i := 0; i < 100; i++ {
		resp, err = http.Get("http://" + addr + "/api/status")
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Contains(b, []byte(`"servers"`)) {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	http.DefaultClient.CloseIdleConnections()

	// A second server on the same port fails to bind.
	if err := New(Config{Store: newStore(t), Logger: slog.New(slog.DiscardHandler)}).ListenAndServe(context.Background(), addr); err == nil {
		t.Fatal("bind on used port succeeded")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("ListenAndServe did not return within a second")
	}
}

func TestListenNetwork(t *testing.T) {
	for addr, want := range map[string]string{
		"0.0.0.0:80":           "tcp4",
		"127.0.0.1:80":         "tcp4",
		"[::ffff:10.0.0.1]:80": "tcp4",
		"[::]:80":              "tcp6",
		"[::1]:80":             "tcp6",
		"localhost:80":         "tcp",
		":80":                  "tcp",
		"nonsense":             "tcp",
	} {
		if got := listenNetwork(addr); got != want {
			t.Errorf("listenNetwork(%q) = %q, want %q", addr, got, want)
		}
	}
}

// lockedBuffer is a bytes.Buffer safe for a logger and a test to share.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// serveFamily starts a status page on host with a free port and returns the
// address it logged.
func serveFamily(t *testing.T, host string) string {
	t.Helper()
	var logs lockedBuffer
	s := New(Config{Store: newStore(t), Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.ListenAndServe(ctx, net.JoinHostPort(host, "0")) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var line struct{ Addr string }
		if json.Unmarshal([]byte(logs.String()), &line) == nil && line.Addr != "" {
			return line.Addr
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no listen line in %q", logs.String())
	return ""
}

func reachable(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// An IPv4 host listens on IPv4 only.
func TestListenIPv4Only(t *testing.T) {
	addr := serveFamily(t, "0.0.0.0")
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "0.0.0.0" {
		t.Fatalf("listen address %q", addr)
	}
	if !reachable(net.JoinHostPort("127.0.0.1", port)) {
		t.Fatal("not reachable over IPv4")
	}
	if hasIPv6Loopback() && reachable(net.JoinHostPort("::1", port)) {
		t.Fatal("reachable over IPv6")
	}
}

// An IPv6 host listens on IPv6 only.
func TestListenIPv6Only(t *testing.T) {
	if !hasIPv6Loopback() {
		t.Skip("no IPv6 loopback")
	}
	addr := serveFamily(t, "::")
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "::" {
		t.Fatalf("listen address %q", addr)
	}
	if !reachable(net.JoinHostPort("::1", port)) {
		t.Fatal("not reachable over IPv6")
	}
	if reachable(net.JoinHostPort("127.0.0.1", port)) {
		t.Fatal("reachable over IPv4")
	}
}

func hasIPv6Loopback() bool {
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		return false
	}
	ln.Close()
	return true
}
