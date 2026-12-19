# Master Server

![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/jbltx/master-server)
[![CI](https://github.com/jbltx/master-server/actions/workflows/ci.yml/badge.svg)](https://github.com/jbltx/master-server/actions/workflows/ci.yml)
[![PkgGoDev](https://pkg.go.dev/badge/github.com/jbltx/master-server)](https://pkg.go.dev/github.com/jbltx/master-server)
[![GoReportCard](https://goreportcard.com/badge/jbltx/master-server)](https://goreportcard.com/report/github.com/jbltx/master-server)
![GitHub](https://img.shields.io/github/license/jbltx/master-server)

A [Go](https://go.dev) implementation of Valve's legacy [Master Server Query Protocol](https://developer.valvesoftware.com/wiki/Master_Server_Query_Protocol). Game servers register with the master server over UDP, and clients ask it for a list of servers.

- A server and an interactive client in one binary, plus Go packages.
- Every list filter key, including `nor`, `nand` and `collapse_addr_hash`.
- Rate limiting per address and in total, against UDP amplification.
- Storage in memory or in MongoDB.
- A read-only status page with counters, as HTML and JSON.
- Prebuilt binaries for Linux, macOS and Windows, on amd64 and arm64.

## Install

Download an archive from the [releases page](https://github.com/jbltx/master-server/releases) and check it with `checksums.txt`:

```sh
shasum -a 256 -c checksums.txt --ignore-missing
```

Or build it with Go 1.27 or later. Add `-tags nomongo` to leave out the MongoDB driver:

```sh
go install github.com/jbltx/master-server@latest
go install -tags nomongo github.com/jbltx/master-server@latest
```

## Quick start

```sh
master-server                          # listens on UDP port 27010
master-server client 127.0.0.1:27010   # in another terminal
```

```text
>> JOIN
registered 127.0.0.1:53249
>> LIST
127.0.0.1:53249
1 servers
```

## Documentation

User manual:

- [Getting started](docs/getting-started.md): install, first run, register and list a server.
- [Configuration](docs/configuration.md): config file, environment variables, flags, `setup`.
- [Filters](docs/filters.md): every filter key, with examples.
- [Client](docs/client.md): the `client` subcommand.
- [Operations](docs/operations.md): status page, logs, rate limits, troubleshooting.
- [Deployment](docs/deployment.md): running it as a service or in a container.

Technical manual:

- [Protocol](docs/protocol.md): the wire format and what was checked against other implementations.
- [Architecture](docs/architecture.md): packages and packet flow.
- [Library](docs/library.md): using the Go packages.
- [Development](docs/development.md): building, testing and releasing.

## Limitations

- IPv4 only.
- No Valve game server binary was run against this server. [Protocol](docs/protocol.md) lists what was checked.

## Licence

MIT. See [LICENSE](LICENSE).
