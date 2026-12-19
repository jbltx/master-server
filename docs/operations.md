# Operations

This page is for running `master-server` day to day: the status page and its counters, the logs, rate limiting, expiry, and troubleshooting by symptom.

## Status page

The status page is a small read-only HTTP server. It is off by default.

### Turning it on

Set `dashboard.port` to a TCP port, in the config file or with `MASTERSERVER_DASHBOARD_PORT`:

```yaml
dashboard:
    port: 8080
    host: 127.0.0.1
```

At start the server logs:

```text
level=INFO msg="status page listening" addr=127.0.0.1:8080
```

### Routes

| Route | Content |
| --- | --- |
| `/` | HTML page: version, start time, uptime, counters and the registered servers |
| `/api/status` | the same data as JSON |

Only `GET` and `HEAD` are accepted. Other methods get `405 method not allowed` with `Allow: GET, HEAD`. Other paths get `404 page not found`.

The page lists at most 1000 servers. Beyond that the list is cut and `truncated` is `true`.

### Security

- The page only reads. It cannot change the server or its list.
- It has no authentication. Anyone who can reach the port sees the list of servers and the counters.
- It listens on `127.0.0.1` by default, so only the same machine can reach it. To reach it from elsewhere, set `dashboard.host` to another address, or put it behind a reverse proxy that adds authentication. `dashboard.host` accepts IPv4 and IPv6 addresses. An IPv4 address listens on IPv4 only, and an IPv6 address on IPv6 only.
- When `dashboard.host` is not a loopback address, the server logs this warning at start:

  ```text
  level=WARN msg="the status page has no authentication and is reachable from other machines" host=0.0.0.0
  level=INFO msg="status page listening" addr=0.0.0.0:8080
  ```

  `0.0.0.0` means every IPv4 interface. The page is not reachable over IPv6 then; use `::` for every IPv6 interface.

- Every response carries these headers:

  | Header | Value |
  | --- | --- |
  | `Content-Security-Policy` | `default-src 'none'; style-src 'unsafe-inline'` |
  | `X-Content-Type-Options` | `nosniff` |
  | `Referrer-Policy` | `no-referrer` |
  | `Cache-Control` | `no-store` |

- The HTTP server has timeouts (5 s to read headers, 10 s to read a request, 15 s to write a response, 60 s idle) and accepts at most 8 KiB of headers.

### When the port is taken

If the status page cannot listen, the whole server stops with status 1:

```text
error: status page: listen tcp 127.0.0.1:8080: bind: address already in use
```

The UDP server may have logged `master server listening` just before; it stops too.

### The JSON document

```sh
curl http://127.0.0.1:8080/api/status
```

```json
{
  "version": "v0.1.1",
  "started_at": "2026-12-19T21:20:11Z",
  "uptime_seconds": 1,
  "stats": {
    "received": 2,
    "rate_limited": 0,
    "global_limited": 0,
    "queue_full": 0,
    "not_ipv4": 0,
    "malformed": 0,
    "store_errors": 0,
    "list_requests": 0,
    "challenges": 1,
    "registrations": 1,
    "refreshes": 0,
    "bad_challenges": 0,
    "quits": 0,
    "replies": 1
  },
  "servers": {
    "count": 1,
    "truncated": false,
    "list": [
      {
        "endpoint": "127.0.0.1:51332",
        "name": "",
        "gamedir": "cstrike",
        "map": "de_dust",
        "players": 1,
        "max": 4,
        "bots": 0,
        "type": "d",
        "os": "l",
        "secure": false,
        "password": false,
        "region": 255,
        "version": "1.0.0.28",
        "product": "cstrike",
        "tags": "",
        "app_id": 0,
        "last_heartbeat": "2026-12-19T21:20:12Z"
      }
    ]
  }
}
```

| Field | Meaning |
| --- | --- |
| `version` | version of the running binary |
| `started_at` | when the status page was created, at server start, in UTC (RFC 3339) |
| `uptime_seconds` | whole seconds since `started_at` |
| `stats` | the counters; see [Counters](#counters) |
| `servers.count` | number of servers in `list` |
| `servers.truncated` | `true` when there were more than 1000 servers and the list was cut |
| `servers.list[].endpoint` | address and port the game server registered from |
| `servers.list[].name` | `name` key of the registration; empty when not sent |
| `servers.list[].gamedir` | game directory |
| `servers.list[].map` | current map |
| `servers.list[].players` | players |
| `servers.list[].max` | maximum players |
| `servers.list[].bots` | bots |
| `servers.list[].type` | `d` dedicated, `l` listen, `p` proxy, as sent |
| `servers.list[].os` | `l` Linux, `w` Windows, `o` macOS, as sent, lower-cased |
| `servers.list[].secure` | the server sent `secure` `1` |
| `servers.list[].password` | the server sent `password` `1` |
| `servers.list[].region` | region code; `255` when the server sent none. See [Filters](filters.md#region) |
| `servers.list[].version` | game version |
| `servers.list[].product` | product name |
| `servers.list[].tags` | `gametype` key of the registration |
| `servers.list[].app_id` | `appid` key; `0` when not sent |
| `servers.list[].last_heartbeat` | time of the last accepted registration, in UTC |

Expired servers are not listed. The `gamedata` key is not shown.

## Counters

The counters start at 0 when the server starts. They are not saved.

| JSON name | Page label | Incremented when |
| --- | --- | --- |
| `received` | Datagrams received | a UDP datagram is read, before any check; it includes datagrams dropped later |
| `rate_limited` | Rate limited (per address) | a datagram is dropped by the per-address limit |
| `global_limited` | Rate limited (global) | a datagram is dropped by the global limit |
| `queue_full` | Dropped, queue full | a datagram is dropped because the queue of its worker (1024 datagrams) is full |
| `not_ipv4` | Dropped, not IPv4 | a datagram is dropped because its sender is not IPv4 |
| `malformed` | Malformed | a datagram is empty, starts with an unknown byte, or is a list request, challenge request, registration or quit packet that does not parse |
| `store_errors` | Store errors | a read or write to the storage driver fails while handling a packet |
| `list_requests` | List requests | a list reply is built; a client that reads several pages counts once per page |
| `challenges` | Challenges issued | a new challenge is issued, including the one sent after a registration when none was pending; the pending challenge sent again after a wrong one does not count |
| `registrations` | Registrations | a registration adds a server that was not listed, or whose entry had expired |
| `refreshes` | Refreshes | a registration updates a server that was listed |
| `bad_challenges` | Bad challenges | a registration has no pending challenge for its address, or the wrong one |
| `quits` | Quits | a quit packet removes a listed server |
| `replies` | Datagrams sent | a reply is sent |

## Logs

The server writes logs to standard error, one line per event, as `key=value` text:

```text
time=2026-12-19T16:20:05.326-05:00 level=INFO msg="server registered" endpoint=127.0.0.1:53249 gamedir=cstrike map=de_dust
```

The level is `INFO` by default. `-v` (or `--verbose`) turns on `DEBUG`, which adds a line for every heartbeat of a listed server (`server refreshed`), every quit for an address that is not listed, every malformed packet and every bad challenge. Debug lines come from senders you do not control, so leave `-v` off in production unless you are looking into a problem.

A few start-up messages are plain lines, not `key=value` logs: `warning: ...` lines about the config file, unknown keys, unknown `MASTERSERVER_*` variables and a `database.url` that the memory driver ignores (see [Configuration](configuration.md#unknown-keys-and-variables)), `Invalid configuration: ...`, and `error: ...` before an exit with status 1.

### Messages

| Message | Level | When | What to do |
| --- | --- | --- | --- |
| `master server listening` | INFO | the UDP socket is open; `addr` is the address | nothing |
| `status page listening` | INFO | the status page is open | nothing |
| `the status page has no authentication and is reachable from other machines` | WARN | `dashboard.host` is not a loopback address | make sure that is intended; see [Security](#security) |
| `server registered` | INFO | a new game server is listed | nothing |
| `server refreshed` | DEBUG | a listed game server sent a heartbeat; logged on every heartbeat | nothing; this is the busiest line |
| `server quit` | INFO, DEBUG | a quit packet arrived. INFO with `registered=true` when a listed server was removed; DEBUG with `registered=false` when no listed server had that address | nothing |
| `datagrams dropped` | WARN | datagrams were dropped by a rate limit or a full queue | see below |
| `read error, retrying` | WARN | reading the UDP socket failed; the server retries after `backoff` (5 ms doubling up to 500 ms) | if it repeats, check the network interface |
| `write reply` | WARN | sending a reply failed | usually the sender's network; check if it repeats |
| `list servers`, `store challenge`, `take challenge`, `upsert server`, `delete server` | ERROR | the storage driver failed; `store_errors` grows | check MongoDB and the connection |
| `status: read store` | ERROR | the status page could not read the list; it answered 500 | check MongoDB and the connection |
| `generate challenge` | ERROR | the system random source failed | check the host |
| `packet handler panicked` | ERROR | a bug while handling one packet; the server keeps running | report it with the line |
| `closing the store` | ERROR | closing the storage driver failed at shutdown | check MongoDB |
| `empty datagram dropped` | DEBUG | an empty datagram | nothing |
| `unknown packet dropped` | DEBUG | the first byte is not a known request; `first` is its value | nothing, unless it is your game server |
| `malformed list request`, `malformed challenge request`, `malformed registration`, `malformed quit dropped` | DEBUG | a packet that does not parse | check the sender if it is your game server |
| `registration with invalid challenge` | DEBUG | a registration without the right challenge; `pending=false` means none was pending and the server replies with a new challenge; `pending=true` means it was wrong and the server sends the pending challenge again | see [Troubleshooting](#my-game-server-is-not-listed) |

The status page also logs errors of its HTTP server at WARN.

### The "datagrams dropped" line

```text
level=WARN msg="datagrams dropped" rate_limited=3 global_limited=0 queue_full=0 since=14.0565535s
```

It sums the drops since the previous line. The first drop is logged at once. After that, a line is written only when a datagram is dropped at least 10 seconds after the previous line, so there is at most one line every 10 seconds. `since` is the time since the previous line. Drops that happen after the last line are counted on the status page but reach the log only with the next drop, possibly much later.

## Rate limiting

### What is limited

The server limits datagrams, not requests or bytes. The reader checks every datagram right after it is read, before it is queued for a worker:

1. The global limit: datagrams per second from all senders together.
2. The per-address limit: datagrams per second from one IPv4 address, all ports together.

A datagram over a limit is dropped without a reply and counted in `global_limited` or `rate_limited`. Both limits are token buckets: a sender can send a burst at once, then the steady rate.

| Key | Default | Meaning |
| --- | --- | --- |
| `ratelimit.persecond` | `10` | steady datagrams per second per address |
| `ratelimit.burst` | `60` | datagrams one address may send at once; at least `1` when `ratelimit.persecond` is set |
| `ratelimit.global` | `5000` | steady datagrams per second in total; the global burst is one second's worth |

Set `ratelimit.persecond` or `ratelimit.global` to `0` to turn that limit off.

### Choosing values

- One list request returns up to `pagesize` servers, 231 by default. A client lists 1000 servers with 5 requests, well within the default burst of 60. Keep `pagesize` at 231 unless you have a reason not to.
- A heartbeat from a game server costs 2 datagrams: a challenge request and a registration.
- All game servers behind one public IP share one bucket. If you host many game servers behind one address, raise `ratelimit.persecond` and `ratelimit.burst`, or they will miss heartbeats.
- The [client](client.md) retries a request once after a timeout, so a dropped request costs 2 tokens.
- Watch `rate_limited` and `global_limited` on the status page. If they grow while real players cannot list servers, the limits are too low.

### The address table

The per-address buckets live in a table of at most 65,536 addresses. When an address not in the table arrives, and at least `burst / persecond` seconds (6 s by default) have passed since the last sweep, the table is swept: addresses whose bucket has refilled are removed, since a fresh bucket behaves the same. When the table is still full, new addresses share a single overflow bucket with the same rate and burst. In a flood from many addresses, those new senders compete for 10 datagrams per second together, while addresses already in the table keep their own bucket.

### Why the limits exist

A list request is small and its reply can be large. Over UDP the sender's address is not checked, so an attacker can send requests with the address of a victim, and an open master server sends the replies to the victim. This is UDP amplification.

The worst case, derived from the code:

- The smallest list request the server accepts is 2 bytes. The largest list reply is 1398 bytes of UDP payload (231 addresses of 6 bytes, the header and the end marker; see `MaxPageSize` in `server/server.go`). Each accepted datagram gets at most one reply. That gives at most about 700 times the request size, when at least 231 servers match.
- With a spoofed source, the per-address bucket that applies is the victim's. With the defaults, one victim address receives at most 60 replies at once (about 84 KB), then 10 per second (about 14 KB/s of payload).
- Across all victims, the global limit caps replies at 5000 per second, about 7 MB/s of payload, after an initial burst of 5000 replies.

These figures are payload bytes, without IP and UDP headers. Turning a limit off removes its bound.

## Expiry

| Key | Default | Meaning |
| --- | --- | --- |
| `heartbeatexpiration` | `600` | seconds a game server stays listed after its last accepted registration |
| `challengeexpiration` | `30` | seconds a challenge number stays valid |

To stay listed, a game server must register again before `heartbeatexpiration` passes. Each registration is two steps: it asks for a challenge, then sends its registration with that challenge, within `challengeexpiration` seconds and from the same IP address and port. A challenge registers at most once: a matching registration uses it up. A registration with a missing, wrong or expired challenge is not accepted. When the challenge is wrong, the server keeps the pending one, restarts its expiry time and sends it again, so a forged packet cannot throw away the challenge of the real game server. When none is pending, the server replies with a new challenge. Either reply is in the Xash3D FWGS form when the sender asked for its challenge in that form (see [Protocol](protocol.md#the-registration-exchange)).

Expired servers never appear in lists, on the status page or in counts.

With the `memory` driver, the list lives in the process. After a restart it is empty, and each game server reappears at its next heartbeat. With the `mongo` driver, the list survives a restart. MongoDB removes expired entries with TTL indexes, which the server creates or updates at start to match the configured expirations.

## Troubleshooting

### My game server is not listed

- **It registered with a region.** A server that sent a region code only appears in list requests for that region or for all regions. Compare `region` on the status page with what the game client asks for. See [Filters](filters.md#region).
- **The registration failed.** Run the server with `-v` and look for `registration with invalid challenge` or `malformed registration` from the game server's address. Check `bad_challenges` and `malformed` on the status page.
  - The challenge is tied to the address and port the request came from. A NAT that changes the source port between the challenge request and the registration makes every registration fail.
  - The challenge expires after `challengeexpiration` seconds.
- **The packets never arrive.** If `received` does not grow when the game server starts, check the address and port it uses, the `host` and `port` of the master server, and firewalls on both sides.
- **The packets are dropped.** Check `rate_limited`, `global_limited` and `queue_full`, and look for `datagrams dropped` in the log. Several game servers behind one IP share one bucket.
- **It expired.** It must send a heartbeat more often than every `heartbeatexpiration` seconds.
- **The master server restarted** with the `memory` driver. Wait for the next heartbeat.

### The client times out

- The master server is not running, or not on that address and port. On the same machine, a closed port usually gives `connection refused` at once.
- The requests were rate limited. Check `rate_limited` and `global_limited`, and wait a few seconds.
- A firewall drops UDP traffic to the master server, or the replies back.
- The server listens on `127.0.0.1` (`host`) and the client is on another machine.

See [Client](client.md#timeouts-and-errors) for the exact messages.

### The list is empty with a filter

- Run the same `LIST` without the filter. If servers appear, the filter is the cause.
- Check the [traps](filters.md#traps): `\empty\1` means not empty, `\white\1` matches nothing, `\appid\N` never matches servers that sent no app id, and conditions on keys the servers never sent are false.
- Check the `N` of `nor` and `nand`; it counts every pair inside, including nested groups. See [Filters](filters.md#nor-and-nand).
- Keys are case-sensitive. An unknown key is skipped, so a misspelled key does not filter at all.

### The server uses memory although I set a MongoDB URL

- The config file has `database.driver: memory`, as files written on first run by 0.1.0 and 0.1.1, files saved by `setup` with the memory driver and `examples/config.yaml` do. A URL alone does not switch the driver while that key is set. The server prints `warning: database.url is set but database.driver is memory, so the URL is ignored; set database.driver to mongo to use MongoDB` at start. Set `database.driver: mongo` (or `MASTERSERVER_DATABASE_DRIVER=mongo`). See [Configuration](configuration.md#storage-drivers).
- The variable name is misspelled. The server prints `warning: unknown environment variable ... is ignored` at start.
- Check: after restarting with `mongo`, the list survives a restart, and a wrong URL makes the server exit with an error naming MongoDB.

### The status page does not open

- `dashboard.port` is `0`, so the page is off. The log has no `status page listening` line.
- It listens on `127.0.0.1` and you are on another machine. Set `dashboard.host`, keeping [Security](#security) in mind.
- You open `https://`; the page serves plain HTTP only.
- A path other than `/` or `/api/status` returns 404.

### The server exits at start

| Output | Cause |
| --- | --- |
| `Invalid configuration: ...` | a bad value; see [Configuration](configuration.md#validation-errors) |
| `error: setup cancelled; the configuration is still invalid` | the config was invalid, the server started setup, and you pressed Ctrl-C; see [Configuration](configuration.md#when-the-server-runs-setup-by-itself) |
| `error: invalid configuration from the -p flag or MASTERSERVER_* environment variables; setup cannot fix it, change or unset them` | the file is valid, but `-p` or a variable is not; see [Configuration](configuration.md#when-the-server-runs-setup-by-itself) |
| `error: config file ...: no such file or directory` | the `-c` file does not exist |
| `error: decode config: ...` | a value of the wrong type in the file or environment |
| `error: server: listen "...": ... address already in use` | another process uses the UDP port |
| `error: status page: listen tcp ...: address already in use` | another process uses the status page port |
| `error: store: unknown driver "mongo" ...` | a `nomongo` binary given a `mongo` config; see [Configuration](configuration.md#building-without-mongodb) |
| an error naming MongoDB | the `mongo` driver could not connect or create its indexes |

## See also

- [Configuration](configuration.md)
- [Deployment](deployment.md)
- [Client](client.md)
- [Filters](filters.md)
- [Architecture](architecture.md)
