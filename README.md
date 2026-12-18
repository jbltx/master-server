# Master Server

![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/jbltx/master-server)
[![CI](https://github.com/jbltx/master-server/actions/workflows/ci.yml/badge.svg)](https://github.com/jbltx/master-server/actions/workflows/ci.yml)
[![PkgGoDev](https://pkg.go.dev/badge/github.com/jbltx/master-server)](https://pkg.go.dev/github.com/jbltx/master-server)
[![GoReportCard](https://goreportcard.com/badge/jbltx/master-server)](https://goreportcard.com/report/github.com/jbltx/master-server)
![GitHub](https://img.shields.io/github/license/jbltx/master-server)
![WIP](https://img.shields.io/badge/-WIP-red)

A [Go][] implementation of Valve's legacy [Master Server Query Protocol](https://developer.valvesoftware.com/wiki/Master_Server_Query_Protocol), server and client side. Game servers register with the master server over UDP, and clients ask it for a list of servers.

## Install

You need the Go version named in [go.mod](go.mod) (currently 1.27).

```sh
go install github.com/jbltx/master-server@latest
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
| `domain` | `localhost` | Domain name of the server |
| `heartbeatexpiration` | `600` | Seconds before a server that stopped sending heartbeats is dropped |
| `challengeexpiration` | `30` | Seconds a challenge number stays valid |
| `dashboard.port` | `3000` | Reserved, unused |
| `database.driver` | `memory` | `memory` or `mongo` |
| `database.url` | empty | MongoDB connection string |
| `database.name` | empty | MongoDB database name |

A file with `database.url` set and no `database.driver` uses `mongo`.

Every key can be set with an environment variable: prefix `MASTERSERVER_`, upper case, dots replaced by underscores, for example `MASTERSERVER_DATABASE_URL`. This works without a config file. Precedence is: flag, environment, file, default.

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

The server honours the region of a list request and these filter keys: `gamedir`, `map`, `secure`, `linux`, `empty` (not empty) and `full` (not full). Other filter keys are ignored.

## Limitations

- IPv4 only.
- Filter keys other than those above are ignored.
- The byte order of the challenge number (little-endian) has not been confirmed against a real game server.
- The dashboard setting is reserved and unused.

## Learn more

- [Valve Developer Community](https://developer.valvesoftware.com/wiki/Main_Page)

[Go]: https://go.dev
