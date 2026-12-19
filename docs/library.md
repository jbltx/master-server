# Library

This page shows how to use the packages of `github.com/jbltx/master-server` from your own Go program: query a master, register a game server, run a master, and write a store driver. It is for Go developers.

Every code block on this page is taken from a runnable example in the repository, so it compiles and `go test` checks its output. The examples are in [`valve/example_test.go`](../valve/example_test.go), [`client/example_test.go`](../client/example_test.go), [`server/example_test.go`](../server/example_test.go) and [`store/example_test.go`](../store/example_test.go).

```sh
go get github.com/jbltx/master-server@latest
```

## Which package to import

| Package | Use it to |
| --- | --- |
| `github.com/jbltx/master-server/client` | Query a master, or register a game server with one. |
| `github.com/jbltx/master-server/server` | Run a master server in your program. |
| `github.com/jbltx/master-server/store` | Open a store, or write a driver. |
| `github.com/jbltx/master-server/store/memory` | Register the in-process `memory` driver (blank import). |
| `github.com/jbltx/master-server/store/mongo` | Register the `mongo` driver (blank import). Not available with `-tags nomongo`. |
| `github.com/jbltx/master-server/store/storetest` | Run the conformance suite against your driver. |
| `github.com/jbltx/master-server/status` | Serve the read-only HTTP status page. |
| `github.com/jbltx/master-server/valve` | Encode and decode packets, parse and match filters. |

## Query a master server

`client.Dial` opens one UDP socket to a master. `List` follows pages until the end-of-list marker and returns every address. From `ExampleClient_List`:

```go
c, err := client.Dial(addr, client.WithTimeout(2*time.Second), client.WithRetries(2))
if err != nil {
	fmt.Println(err)
	return
}
defer c.Close()
```

```go
servers, err := c.List(ctx, valve.RegionEurope, `\gamedir\cstrike`)
if err != nil {
	fmt.Println(err)
	return
}
```

- `WithTimeout` sets how long to wait for each reply. The default is 3 seconds.
- `WithRetries` sets how many times a request is sent again after a timeout. The default is 1, so two attempts.
- The context bounds the whole call. Its deadline wins when it comes before the reply timeout.
- When every attempt times out, the error wraps `client.ErrTimeout` and `os.ErrDeadlineExceeded`. Test it with `errors.Is`.
- `List` fails if a page that is not the last one is empty or does not move past the previous page, or after `client.MaxPages` (10000) pages.
- A `Client` is not safe for concurrent use.

The filter syntax is in [filters](filters.md). Regions are constants such as `valve.RegionEurope` and `valve.RegionAll`; see [protocol](protocol.md#regions).

## Register a game server

`Register` asks for a challenge, then sends the registration with that number. The master identifies the game server by the client's socket address, so keep the same `Client` for the life of the game server. From `ExampleClient_Register`:

```go
info := valve.ServerInfo{Protocol: 48, GameDir: "valve", Map: "crossfire", Max: 16, OS: valve.Linux, Region: valve.RegionAll}

// Register asks for a challenge, then sends the registration. The master
// sends no acknowledgement. Call it again before the heartbeat expiration
// to stay listed.
if err := c.Register(ctx, info); err != nil {
	fmt.Println(err)
	return
}
```

```go
// Quit removes the server at once.
if err := c.Quit(ctx); err != nil {
	fmt.Println(err)
	return
}
```

- `Register` replaces `info.Challenge` with the number received.
- The master sends no acknowledgement. A nil error means only that the registration was sent.
- To stay listed, call `Register` again before the master's heartbeat expiration (600 seconds by default in the command). See [protocol](protocol.md#the-registration-exchange).
- `Challenge` alone returns a challenge number, if you want to build the registration yourself.

## Run a master server in your program

Open a store, create the server with options, and serve until a context is cancelled. From `ExampleServer`:

```go
// Open a store. The caller owns it and closes it.
st, err := store.Open(ctx, "memory", store.Options{
	HeartbeatExpiration: 10 * time.Minute,
	ChallengeExpiration: 30 * time.Second,
})
if err != nil {
	fmt.Println(err)
	return
}
defer st.Close(ctx)

srv := server.New(st,
	server.WithLogger(slog.New(slog.DiscardHandler)),
	server.WithPageSize(100),
	server.WithRateLimit(20, 100),
	server.WithGlobalRateLimit(10000),
	server.WithWorkers(4),
	server.WithRequestTimeout(2*time.Second),
)

// Serve on a socket of your own; ListenAndServe(ctx, ":27010") binds one for you.
conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
if err != nil {
	fmt.Println(err)
	return
}
serveCtx, stop := context.WithCancel(ctx)
defer stop()
done := make(chan error, 1)
go func() { done <- srv.Serve(serveCtx, conn) }()
```

The memory driver needs a blank import to register itself:

```go
import _ "github.com/jbltx/master-server/store/memory" // registers the "memory" driver
```

Stop the server and read its counters:

```go
// Stop the server: cancel its context and wait for Serve to return.
stop()
fmt.Println("serve:", <-done)

// These counters are settled: the server counts them before it writes the
// reply that the client waited for. Replies is counted after the write,
// so it is only settled once Serve has returned.
s := srv.Stats()
fmt.Println("challenges:", s.Challenges)
fmt.Println("registrations:", s.Registrations)
fmt.Println("list requests:", s.ListRequests)
fmt.Println("replies:", s.Replies)
```

| Option | Default | Notes |
| --- | --- | --- |
| `WithLogger` | `slog.Default()` | A nil logger is ignored. |
| `WithPageSize` | 231 (`DefaultPageSize`) | Clamped to 1..231 (`MaxPageSize`). |
| `WithRateLimit` | 10 per second, burst 60 | Per IPv4 address. A rate of 0 or less turns it off. |
| `WithGlobalRateLimit` | 5000 per second | All senders. A rate of 0 or less turns it off. |
| `WithWorkers` | 8 | Minimum 1. |
| `WithRequestTimeout` | 5 seconds | Store deadline for one packet. Values of 0 or less are ignored. |

- `Serve` closes the socket when the context is done, and returns nil.
- `Stats` is safe to call at any time. Each counter is read on its own, so a snapshot taken while packets flow is not atomic as a whole.
- The caller owns the store and closes it after `Serve` returns.

## Add the status page

`status.New` takes the store and the server's `Stats` method. `Handler` returns an `http.Handler` you can mount; `ListenAndServe(ctx, addr)` runs its own HTTP server until the context is done. From `Example_statusPage` in the `server` examples:

```go
srv := server.New(st)
page := status.New(status.Config{Version: "example", Store: st, Stats: srv.Stats})

rec := httptest.NewRecorder()
page.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/status", nil))
```

The page has no authentication. Listen on a loopback address, or put it behind something that has. See [operations](operations.md).

## Encode and decode packets

The `valve` package has no I/O. From `ExampleParseListResponse`:

```go
a, _ := valve.ParseEndpoint("1.2.3.4:27015")
b, _ := valve.ParseEndpoint("5.6.7.8:27016")
packet := valve.MarshalListResponse([]valve.Endpoint{a, b}, true)
fmt.Printf("% X\n", packet)

endpoints, final, err := valve.ParseListResponse(packet)
if err != nil {
	fmt.Println(err)
	return
}
fmt.Println(endpoints, final)
```

From `ExampleParseRegistration`:

```go
packet := []byte("0\n\\protocol\\48\\challenge\\4161802725\\players\\0\\max\\32\\bots\\3" +
	"\\gamedir\\valve\\map\\rats_bathroom\\os\\l\\region\\255\\product\\valve\n")
info, err := valve.ParseRegistration(packet)
if err != nil {
	fmt.Println(err)
	return
}
fmt.Println(info.Protocol, info.Challenge, uint32(info.Challenge))
```

### Parse and apply a filter

`ParseFilter` never fails. `Match` takes the region of the request, the server's address and its details. From `ExampleParseFilter`:

```go
f := valve.ParseFilter(`\gamedir\cstrike\secure\1\nor\1\map\de_dust`)
ep, _ := valve.ParseEndpoint("1.2.3.4:27015")

aztec := valve.ServerInfo{GameDir: "cstrike", Map: "de_aztec", Secure: true, Region: valve.RegionEurope}
dust := valve.ServerInfo{GameDir: "cstrike", Map: "de_dust", Secure: true, Region: valve.RegionEurope}

fmt.Println(f.Match(valve.RegionAll, ep, aztec))
fmt.Println(f.Match(valve.RegionAll, ep, dust))
fmt.Println(f.Match(valve.RegionAsia, ep, aztec))
```

This prints `true`, `false`, `false`. `CollapseAddr` reports whether the filter asks for one server per IP address; the server applies that while paging, not `Match`.

## Write a store driver

A driver is a function that opens a `store.Store`. Register it from `init`, and it can be opened by name with `store.Open`. The code below is the whole driver and test from [`store/example_test.go`](../store/example_test.go). It keeps everything in maps; the [memory driver](../store/memory/memory.go) is a fuller version of the same idea.

```go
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
```

The contract to respect, from the `Store` interface in [`store/store.go`](../store/store.go):

- Be safe for concurrent use. The server calls the store from several workers.
- Treat an expired challenge or server as absent, everywhere, even if your backend removes old data later.
- A challenge is taken once: `TakeChallenge` removes it, even when it has expired.
- `UpsertServer` reports `created` when the endpoint was not registered or had expired.
- `ListServers` returns keys strictly greater than `after.Key()`, in ascending key order, at most `limit` of them, and nothing for a `limit` of 0 or less.
- `ListServers` calls `match` at most once per server, in ascending key order, on the calling goroutine. The server keeps state in `match` for `collapse_addr_hash`, so this matters. Do not call it while holding a lock that other calls need.
- `store.Open` has already checked that both expirations are positive.

### Run the conformance suite

[`store/storetest`](../store/storetest) checks all of the above. `storetest.Run` calls your function for a new, empty store per subtest and closes it at the end. Some subtests use expirations of 300 ms and sleep past them, so the suite takes about a second. The test from `store/example_test.go`:

```go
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
```

The imports the driver and its test need:

```go
import (
	"cmp"
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/store/storetest"
	"github.com/jbltx/master-server/valve"
)
```

In your own module, put the driver in its own package, without the `testing` and `storetest` imports, and the test in a `_test.go` file next to it. To use the driver from the `master-server` command, add a blank import in [`cmd/drivers.go`](../cmd/drivers.go) and accept the name in `config.Validate`; see [development](development.md#add-a-store-driver).

## Stability

This is a `v0` module. The API may change between minor versions. Pin a version in your `go.mod`, and read the [changelog](../CHANGELOG.md) before you upgrade.

## See also

- [Protocol](protocol.md)
- [Architecture](architecture.md)
- [Client](client.md)
- [Filters](filters.md)
- [Development](development.md)
