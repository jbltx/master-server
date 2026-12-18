# Master Server

![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/jbltx/master-server)
[![CI](https://github.com/jbltx/master-server/actions/workflows/ci.yml/badge.svg)](https://github.com/jbltx/master-server/actions/workflows/ci.yml)
[![PkgGoDev](https://pkg.go.dev/badge/github.com/jbltx/master-server)](https://pkg.go.dev/github.com/jbltx/master-server)
[![GoReportCard](https://goreportcard.com/badge/jbltx/master-server)](https://goreportcard.com/report/github.com/jbltx/master-server)
![GitHub](https://img.shields.io/github/license/jbltx/master-server)

A [Go][] implementation of Valve's legacy [Master Server Query Protocol](https://developer.valvesoftware.com/wiki/Master_Server_Query_Protocol), server and client side. Game servers register with the master server over UDP, and clients ask it for a list of servers.

## Install

You need the Go version named in [go.mod](go.mod) (currently 1.27).

```sh
go install github.com/jbltx/master-server@latest
```

Prebuilt binaries are on the [releases page](https://github.com/jbltx/master-server/releases), for Linux, macOS and Windows, on amd64 and arm64. Each archive is named `master-server_<version>_<os>_<arch>` (`.zip` for Windows, `.tar.gz` otherwise), where `<os>` is `linux`, `darwin` or `windows` and `<version>` is the tag without its `v`. The `master-server-nomongo_...` archives hold a binary built without the MongoDB driver. `checksums.txt` lists the SHA-256 of every archive:

```sh
shasum -a 256 -c checksums.txt --ignore-missing
```

## Running the server

```sh
master-server              # listen on the configured port (27010 by default)
master-server -p 27011 -v  # another port, debug logging
master-server setup        # interactive setup, saves the config file
```

Flags:

- `-p, --port`: UDP port to listen on. Overrides the config file when given.
- `-c, --config-file`: config file to use. It must exist.
- `-v, --verbose`: log at debug level. Malformed packets are only logged at this level.
- `--version`: print the version.

The server stops on SIGINT or SIGTERM. If the config is invalid, it prints the reason. In a terminal it then runs the interactive setup; otherwise it exits with status 1.

### Configuration

Without `-c`, the server reads `config.yaml` from `~/.master-server`, then from the directory of the executable. If neither exists, it writes the defaults to `~/.master-server/config.yaml` (directory mode `0700`, file mode `0600`, since the file can hold database credentials).

| Key | Default | Meaning |
| --- | --- | --- |
| `port` | `27010` | UDP port |
| `host` | `0.0.0.0` | IPv4 address the UDP server listens on |
| `heartbeatexpiration` | `600` | Seconds before a server that stopped sending heartbeats is dropped |
| `challengeexpiration` | `30` | Seconds a challenge number stays valid |
| `pagesize` | `231` | Servers per list reply, 1 to 231 |
| `ratelimit.persecond` | `10` | Datagrams per second accepted from one IPv4 address; `0` turns this limit off |
| `ratelimit.burst` | `60` | Datagrams one address may send at once |
| `ratelimit.global` | `5000` | Datagrams per second accepted in total; `0` turns this limit off |
| `dashboard.port` | `0` | TCP port of the status page; `0` turns it off |
| `dashboard.host` | `127.0.0.1` | IP address the status page listens on |
| `database.driver` | `memory` | `memory` or `mongo` |
| `database.url` | empty | MongoDB connection string |
| `database.name` | empty | MongoDB database name |

A file with `database.url` set and no `database.driver` uses `mongo`. An old `domain` key is ignored, with a warning; `host` sets the listen address.

Every key can be set with an environment variable: prefix `MASTERSERVER_`, upper case, dots replaced by underscores, for example `MASTERSERVER_DATABASE_URL`. This works without a config file. Precedence is: flag, environment, file, default.

### Rate limiting

The server counts the datagrams it receives, per sender IPv4 address and in total. By default one address may send 10 per second, with bursts of up to 60, and the server accepts 5000 per second from everyone together. Datagrams over a limit are dropped without a reply and counted; the counts are on the status page. Set `ratelimit.persecond` or `ratelimit.global` to `0` to turn that limit off.

The limits exist because a list request is small and its reply can be much larger. Over UDP the sender address can be spoofed, so an open master server without limits can be used to flood a third party with replies (UDP amplification).

### Status page

Set `dashboard.port` to a TCP port to turn on a small read-only HTTP status page:

- `/` shows the version, uptime, the packet counters and the registered servers as HTML.
- `/api/status` returns the same data as JSON.

It has no authentication. It listens on `127.0.0.1` by default; set `dashboard.host` to another address to reach it from other machines, and the server logs a warning when you do. If the page cannot start, for example because its port is taken, the server exits with an error.

### Storage drivers

- `memory` keeps everything in the process. It is the default and needs no setup.
- `mongo` stores challenges and servers in MongoDB. It needs `database.url` and `database.name`.

Build with `-tags nomongo` to leave the MongoDB driver and its dependencies out of the binary:

```sh
go install -tags nomongo github.com/jbltx/master-server@latest
```

## Client

```sh
master-server client 127.0.0.1:27010 [--timeout 3s]
```

It reads commands from stdin and never touches the config file:

- `LIST [filter]`: list servers in every region, optionally filtered, for example `LIST \gamedir\cstrike`.
- `JOIN`: register this socket as a sample cstrike server.
- `QUIT`: tell the master server this socket's server is shutting down.
- `HELP`: show the commands.
- `STOP`: exit. End of input also exits.

## Using the packages

- `github.com/jbltx/master-server/valve`: wire format (requests, replies, filters).
- `github.com/jbltx/master-server/client`: client for listing and registering.
- `github.com/jbltx/master-server/server`: the UDP server.
- `github.com/jbltx/master-server/store`: storage interface and driver registry, with drivers in `store/memory` and `store/mongo`.
- `github.com/jbltx/master-server/status`: the read-only HTTP status page.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jbltx/master-server/client"
	"github.com/jbltx/master-server/valve"
)

func main() {
	c, err := client.Dial("127.0.0.1:27010")
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()
	servers, err := c.List(context.Background(), valve.RegionAll, `\gamedir\cstrike`)
	if err != nil {
		log.Fatal(err)
	}
	for _, s := range servers {
		fmt.Println(s)
	}
}
```

## List filters

The server honours the region of a list request and the filter keys below. All conditions must hold. Matching on text is case-insensitive. Unknown keys are skipped; a flag key with a value other than `1` adds no condition; a condition with an invalid value, or one on data a server never sent, is false.

| Key | Matches servers that |
| --- | --- |
| `\dedicated\1` | are dedicated (type `d`) |
| `\proxy\1` | are spectator proxies (type `p`) |
| `\secure\1` | are secure |
| `\linux\1` | run on Linux |
| `\password\0` / `\password\1` | have no password / have a password |
| `\empty\1` | are not empty |
| `\full\1` | are not full |
| `\noplayers\1` | have no players |
| `\white\1` | are whitelisted; there is no whitelist, so it matches nothing |
| `\gamedir\<dir>` | run that game directory |
| `\map\<map>` | run that map |
| `\appid\<n>` | have that app id |
| `\napp\<n>`, `\nappid\<n>` | do not have that app id |
| `\gametype\<a,b>` | have all those tags (`gametype` key of the registration) |
| `\gamedata\<a,b>` | have all those values in their `gamedata` |
| `\gamedataor\<a,b>` | have at least one of those values in their `gamedata` |
| `\name_match\<pattern>` | have a name matching the pattern; `*` matches any run of characters |
| `\version_match\<pattern>` | have a version matching the pattern |
| `\gameaddr\<ip>` or `\gameaddr\<ip:port>` | are at that address |
| `\nor\<n>` | match none of the next `n` conditions |
| `\nand\<n>` | do not match all of the next `n` conditions |
| `\collapse_addr_hash\1` | one server per IP address |

At most 64 conditions are read and `nor`/`nand` nest at most 8 deep; the rest of the filter is ignored.

## Limitations

- IPv4 only.

Checked against open-source implementations, through the golden tests in [valve/golden_test.go](valve/golden_test.go):

- The challenge number in the reply is little-endian ([FWGS/xash3d-master](https://github.com/FWGS/xash3d-master), [FWGS/pymaster](https://github.com/FWGS/pymaster)).
- A bare `q` is the challenge request and gets a 10-byte reply ([anzz1/hlmaster](https://github.com/anzz1/hlmaster), [wtrsltnk/hlmaster](https://github.com/wtrsltnk/hlmaster)).
- Xash engines send `q\xff`, optionally with a number of their own that is echoed after the challenge ([FWGS/xash3d-fwgs](https://github.com/FWGS/xash3d-fwgs), FWGS/pymaster, FWGS/xash3d-master).
- Registrations with protocol 47, 48 or 49, an unsigned challenge, and with or without a trailing newline (FWGS/xash3d-master, FWGS/xash3d-fwgs, anzz1/hlmaster).
- The 2-byte quit packet `b\n` (FWGS/xash3d-fwgs, FWGS/pymaster).
- The `gametype` filter matches servers holding all the given tags ([serverstf/python-valve](https://github.com/serverstf/python-valve)).

Not checked:

- No Valve game server binary was run against this server.
- Some forms are accepted without a source: a quit packet with a trailing zero byte (`b\n\0`), a challenge written as a signed number, any protocol number, and the registration keys `appid`, `gamedata` and `name`, which none of the cited projects send but which feed the matching filters.

## Learn more

- [Valve Developer Community](https://developer.valvesoftware.com/wiki/Main_Page)

[Go]: https://go.dev
