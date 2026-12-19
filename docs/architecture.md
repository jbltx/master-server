# Architecture

This page explains how the code is built: the packages, the path of a datagram, the goroutines, the rate limiter, the store and the command. It is for people about to change the code.

## Package map

| Package | Role | Imports from this module |
| --- | --- | --- |
| [`valve`](../valve) | Wire format: encode and decode packets, parse and match filters. Pure functions, no I/O. | none |
| [`store`](../store) | The `Store` interface, `Options`, and the driver registry. | `valve` |
| [`store/memory`](../store/memory) | In-process driver, registered as `memory`. | `store`, `valve` |
| [`store/mongo`](../store/mongo) | MongoDB driver, registered as `mongo`. Empty with `-tags nomongo`. | `store`, `valve` |
| [`store/storetest`](../store/storetest) | Conformance suite every driver must pass. | `store`, `valve` |
| [`server`](../server) | The UDP master server: read loop, rate limiter, workers, handlers, counters. | `store`, `valve` |
| [`status`](../status) | Read-only HTTP status page, HTML and JSON. | `server`, `store`, `valve` |
| [`client`](../client) | UDP client: list, challenge, register, quit, and the interactive REPL. | `valve` |
| [`config`](../config) | The `Config` struct, its defaults and `Validate`. | `server` |
| [`cmd`](../cmd) | The command line: config loading, setup, serving, the `client` subcommand. Imports the drivers. | `client`, `config`, `server`, `status`, `store`, `store/memory`, `store/mongo` |
| root (`main.go`) | Calls `cmd.Execute`. | `cmd` |

Dependencies point down towards `valve`: `valve` imports nothing from the module, `store` builds on it, `server` builds on `store`, and only `cmd` ties the drivers, the server and the status page together.

## The path of a datagram

```mermaid
flowchart TD
    A[readLoop reads a datagram] --> B{Sender is IPv4}
    B -- no --> X1[Drop, count NotIPv4]
    B -- yes --> C{rateLimiter allow}
    C -- global limit --> X2[Drop, count GlobalLimited]
    C -- address limit --> X3[Drop, count RateLimited]
    C -- allowed --> D[Pick queue by sender key]
    D --> E{Queue has room}
    E -- no --> X4[Drop, count QueueFull]
    E -- yes --> F[Worker runs serveOne]
    F --> G[handle dispatches on first byte]
    G --> H[Parse with valve]
    H --> I[Read or write the store]
    I --> J[WriteToUDP the reply, count Replies]
```

The functions, all in [`server/server.go`](../server/server.go) unless noted:

1. `readLoop` reads into a 2048-byte buffer and counts `Received`.
2. `valve.EndpointFromUDPAddr` turns the sender into a `valve.Endpoint`. A non-IPv4 sender is dropped.
3. `rateLimiter.allow` ([`server/ratelimit.go`](../server/ratelimit.go)) applies the global bucket, then the bucket of the sender's IPv4 address.
4. The payload is copied, and the datagram is sent without blocking to queue `from.Key() % workers`.
5. A worker calls `serveOne`, which sets the request timeout and recovers panics.
6. `handle` dispatches on the first byte to `handleList`, `handleChallengeRequest`, `handleRegistration` or `handleQuit`.
7. Each handler parses with `valve`, calls the store, and returns the reply, or nil for none.
8. `serveOne` writes the reply with `WriteToUDP` and counts `Replies` after a successful write.

## Concurrency

Goroutines started by `Serve`:

- The reader: `readLoop`, on the goroutine that called `Serve`. It is the only user of the rate limiter, which is not safe for concurrent use.
- The workers: `WithWorkers(n)`, default 8, minimum 1. Each owns one queue.
- The watcher: one goroutine that closes the socket when the context is done, which unblocks the reader.

Why one queue per worker, keyed by sender: every datagram from one address and port goes to the same worker, so packets from one sender are handled in arrival order. A registration is therefore handled after the challenge request sent before it, and a list request sent after a registration from the same socket sees it. A flooding sender can only fill its own queue.

- Each queue holds 1024 datagrams (`queueSizePerWorker`). When it is full, the reader drops the datagram and counts `QueueFull`. It never blocks.
- The reader logs dropped datagrams in one summary line at most every 10 seconds (`dropSummaryInterval`), with counts of rate-limited, globally limited and queue-full drops since the last line.
- Each packet gets a context with the request timeout (`WithRequestTimeout`, default 5 seconds). The store calls use it.
- `serveOne` recovers a panic in a handler, logs it with the sender, and keeps the worker running.
- A read error other than a closed socket, such as an ICMP port unreachable reported on the next read, is logged and retried after a backoff that doubles from 5 ms up to 500 ms. A successful read resets it.
- A read on a closed socket while the context is still live ends `Serve` with that error.
- Shutdown: when the context is done, the watcher closes the socket, the reader returns, the queues are closed, and workers skip what is left in their queue. `Serve` waits for every worker and returns nil.

Counters are `atomic.Uint64` values. `Stats` reads each one and is safe from any goroutine. The `Replies` counter moves after the write, so a client can read a reply before the counter moves.

## The rate limiter

[`server/ratelimit.go`](../server/ratelimit.go) holds token buckets. A bucket refills at its rate up to its burst, and each datagram spends one token.

- It sits in the reader, before the queues, so dropped datagrams cost no worker time and no store call.
- The global bucket is checked first. Its rate is `WithGlobalRateLimit` (default `DefaultGlobalRateLimit`, 5000 per second) and its burst is one second's worth, at least 1.
- Then the bucket of the sender's IPv4 address is checked, whatever the port. Its rate and burst come from `WithRateLimit` (defaults `DefaultRateLimit`, 10 per second, and `DefaultRateBurst`, 60).
- A rate of 0 or less turns that limit off.
- The per-address table holds at most 65536 addresses (`maxLimiterEntries`).
- When an address not in the table arrives and an idle interval (burst / rate) has passed since the last sweep, the table is swept: entries whose bucket has refilled to full are removed, because a fresh bucket behaves the same. Sweeps run at most once per idle interval.
- Addresses that still find the table full share one overflow bucket with the same rate and burst.

## The echo table

[`server/echo.go`](../server/echo.go) remembers, per sender address and port, the echo number of that sender's latest challenge request in the Xash3D FWGS form. After a registration with a missing, expired or wrong challenge, the challenge reply (a new challenge, or the pending one sent again after a wrong one) goes back in the 14-byte form with that number; without an entry it goes back in the 10-byte form. See [protocol](protocol.md#the-registration-exchange).

- A challenge request in the Xash3D FWGS form writes the entry. A plain or old Xash challenge request, a successful registration and a quit remove it.
- An entry expires 1 minute after it was written (`echoTTL`).
- The table holds at most 65536 endpoints (`maxEchoEntries`), because source addresses can be spoofed.
- When a new endpoint arrives and a minute has passed since the last sweep, expired entries are removed. Sweeps run at most once a minute.
- If the table is still full, the new endpoint is not stored, and that sender gets the 10-byte form.
- The table lives in the process, not in the store. When several processes share one database, a process that did not see the challenge request answers with the 10-byte form.

## The store

[`store/store.go`](../store/store.go) defines the interface. Implementations must be safe for concurrent use.

| Method | Contract |
| --- | --- |
| `PutChallenge` | Records the challenge issued to an endpoint, replacing any previous one. |
| `TakeChallenge` | Returns and removes the pending challenge of an endpoint. `found` is false when there is none or it has expired. |
| `UpsertServer` | Registers an endpoint or refreshes its info and heartbeat time. `created` is true when it was not registered or had expired. |
| `DeleteServer` | Removes an endpoint. `deleted` is false when it was not registered. |
| `ListServers` | Returns up to `limit` non-expired servers whose key is strictly greater than `after.Key()`, in ascending key order, keeping those for which `match` returns true. A nil `match` keeps all. |
| `Close` | Releases the store's resources. |

`ListServers` gives its `match` callback a guarantee: it is called at most once per server, in ascending key order, on the calling goroutine. So `match` may keep state between calls. `handleList` relies on this for `collapse_addr_hash`.

### Driver registry

- `store.Register(name, driver)` adds a driver. It panics on an empty name, a nil driver or a duplicate name. Drivers call it from `init`.
- `store.Drivers` returns the sorted names.
- `store.Open(ctx, name, opts)` checks that both expirations are positive, finds the driver and opens it. An unknown name returns an error that lists the registered drivers.
- [`cmd/drivers.go`](../cmd/drivers.go) imports the memory driver. [`cmd/drivers_mongo.go`](../cmd/drivers_mongo.go) imports the MongoDB driver, except with `-tags nomongo`.

### Memory driver

[`store/memory/memory.go`](../store/memory/memory.go):

- Two maps, keyed by endpoint, behind one `sync.Mutex`.
- Expiry is lazy. An expired challenge or server counts as absent, and is removed when it is met.
- A full sweep of both maps runs from `PutChallenge` and `UpsertServer` at most once per challenge expiration.
- `ListServers` collects candidates under the lock, releases it, then sorts and calls `match` outside the lock.
- Data is lost when the process exits.

### MongoDB driver

[`store/mongo/mongo.go`](../store/mongo/mongo.go):

- Two collections in the database named by `Options.Name`: `game-servers` and `challenges`.
- `_id` is the endpoint key as an `int64`. A server document also holds `endpoint` (the `ip:port` text), `info` (one field per `ServerInfo` field, named after the registration key) and `lastHeartbeatDate`. A challenge document holds `value` and `updatedAt`.
- `Open` pings the server, then makes a TTL index on `lastHeartbeatDate` and one on `updatedAt`, with the expirations rounded up to whole seconds (at least 1).
- If an index already exists with another expiration, the server returns error code 85, and the driver changes it with `collMod`. So a new expiration in the config takes effect on the next start.
- MongoDB removes expired documents in the background, not at the exact time. So `TakeChallenge`, `UpsertServer`, `DeleteServer` and `ListServers` also compare times themselves, and `ListServers` filters on `lastHeartbeatDate`.
- `ListServers` sorts on `_id`. Without a `match` it lets MongoDB apply the limit. With one, it reads the cursor until it has `limit` matches.

### The nomongo build tag

[`store/mongo/mongo.go`](../store/mongo/mongo.go) and [`cmd/drivers_mongo.go`](../cmd/drivers_mongo.go) have `//go:build !nomongo`. With `-tags nomongo`, the package keeps only [`doc.go`](../store/mongo/doc.go), the `mongo` driver is not registered, and the MongoDB client library is not linked. If the config asks for `mongo` in such a binary, `serve` adds a hint to the error. CI checks that `go list -deps -tags nomongo .` lists no `mongo-driver` package.

## Keys and ordering

`Endpoint.Key` is `ip<<16 | port`, with the address read big-endian. Keys are unique per endpoint and sort by address, then port. `EndpointFromKey` reverses it.

- Paging depends on it: the seed is the last address of the previous page, and the store returns keys strictly greater than the seed's key.
- `collapse_addr_hash` depends on it: servers on one IP are adjacent in key order, so `handleList` keeps the first server of each IP by remembering the last accepted IP. The seed's IP counts as accepted, because the previous page ended with it.
- The MongoDB driver uses it as `_id`, so the sort is an index scan.

## The status package

[`status/status.go`](../status/status.go) serves `/` (HTML) and `/api/status` (JSON). Only `GET` and `HEAD` are allowed.

- It reads the counters through a `func() server.Stats`, and the servers through `Store.ListServers` with a nil `match`. It never writes to the store and never closes it.
- It lists at most `MaxServers` servers (default 1000), reading 250 per store call, one extra to detect truncation. Store reads time out after 5 seconds.
- It renders HTML with `html/template`, which escapes values. Map names, game directories and server names come from the network.
- Every response has these headers: `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`.
- The HTTP server has read-header, read, write and idle timeouts (5, 10, 15 and 60 seconds) and an 8 KiB header limit. It shuts down with a 5-second grace period when its context is done.
- It has no authentication. The command logs a warning when the page listens on an address that is not loopback.

## The command

[`cmd`](../cmd) builds the `master-server` command with cobra.

- Config precedence, highest first: the `-p` flag, `MASTERSERVER_*` environment variables, the config file, the defaults ([`cmd/config.go`](../cmd/config.go), `loadConfig`).
- The config file is the `-c` file, which must exist; otherwise `~/.master-server/config.yaml`; otherwise `config.yaml` next to the executable. When none exists and `-c` was not given, the defaults are written to `~/.master-server/config.yaml`.
- `loadConfig` warns about unknown keys in the file, unknown `MASTERSERVER_*` variables, and a `database.url` the memory driver ignores. The file written on first run leaves `database.driver` empty.
- `setup` loads the file and the defaults only (`FileOnly`): environment variables and `-p` are not offered and not saved. After saving, it prints a note for each known variable that is set.
- An invalid config starts the interactive setup in a terminal, and is an error otherwise. When the file and the defaults are valid on their own, the invalid value comes from `-p` or the environment, so the command exits with an error without running setup.
- `serve` opens the store, creates the server with the logger, rate limits and page size from the config, and listens.
- With the status page on, `runBoth` runs the UDP server and the status page under one context. When one returns an error, the other is cancelled. It returns after both have returned, with the first error.
- The version shown by `--version` and the status page is `buildVersion` when it is set at link time with `-ldflags "-X github.com/jbltx/master-server/cmd.buildVersion=<version>"`, else the module version from the build info, else `dev`. The Dockerfile sets it.
- `SIGINT` and `SIGTERM` cancel the context. The store is closed last, with a 5-second timeout.

The command does not set the worker count or the request timeout; they keep the `server` defaults. See [configuration](configuration.md) for every key.

## Testing strategy

- Unit tests next to each package.
- Golden tests in [`valve/golden_test.go`](../valve/golden_test.go): fixed bytes from open-source implementations, each naming its project and file. See [protocol](protocol.md#what-was-verified).
- Fuzz targets in [`valve/fuzz_test.go`](../valve/fuzz_test.go): `FuzzParseListRequest`, `FuzzParseListResponse`, `FuzzParseRegistration`, `FuzzParseChallengeResponse`, `FuzzParseChallengeRequest`, `FuzzParseFilter`. Parsers must round-trip what they accept, and the filter must respect its limits. `FuzzHandle` in [`server/server_test.go`](../server/server_test.go) feeds arbitrary datagrams to the server's packet handler.
- The store conformance suite, [`store/storetest`](../store/storetest), run by the memory driver always and by the MongoDB driver when a test database is set.
- Server tests over real loopback sockets, including rate limits, paging, shutdown, read errors and per-sender ordering.
- Runnable examples (`example_test.go` in `valve`, `client`, `server`, `store`), checked by `go test`.
- The end-to-end test, [`e2e_test.go`](../e2e_test.go): it builds the binary, runs it with a config file and a temporary home, drives it with the `client` subcommand, and stops it with `SIGINT`. It is skipped with `-short` and on Windows.

## Design choices

- `valve` has no I/O, so the wire format can be tested and fuzzed alone.
- The default page size is the maximum, so a client lists many servers with few requests, which matters when requests are rate limited.
- Challenges are drawn from 1 to 2^31 - 1, so they read the same whether a game server prints them signed or unsigned.
- Filter parsing never fails, and keeps at most 64 conditions nested at most 8 deep, because the filter comes from the network.
- The rate limiter runs before the queues, and the queues never block the reader.
- The memory driver calls `match` outside its lock.
- The MongoDB driver checks expiry in queries, since TTL deletion is not immediate.

## See also

- [Protocol](protocol.md)
- [Library](library.md)
- [Development](development.md)
- [Configuration](configuration.md)
- [Operations](operations.md)
