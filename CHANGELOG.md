# Changelog

All notable changes to this project are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

## [0.1.3] - 2026-12-19

### Fixed

- A registration with a wrong challenge used up the pending challenge, so a packet with a forged source address could throw away the challenge of a real game server. The pending challenge is now kept and sent again; see [Protocol](docs/protocol.md#the-registration-exchange).
- With `dashboard.host` set to an IPv4 address such as `0.0.0.0`, the status page also listened on IPv6. An IPv4 address now listens on IPv4 only, and an IPv6 address on IPv6 only.
- Ctrl-C during the setup that the server starts for an invalid config exited with status 0. It now exits with status 1.
- In `client`, Ctrl-C at the prompt only took effect after the next line. It now stops the client at once.

### Changed

- `ratelimit.burst: 0` with `ratelimit.persecond` above 0 is now invalid. It was accepted and acted as 1. Set `burst` to 1 or more; see [Configuration](docs/configuration.md#upgrading-from-an-older-config-file).
- `client` exits with status 1 when a command failed during the session, and with status 130 after Ctrl-C or SIGTERM; see [Client](docs/client.md#exit-behaviour).
- `client.RunREPL` returns the new `client.ErrCommandFailed` at `STOP` or end of input when a command failed. It returned nil.

## [0.1.2] - 2026-12-19

### Fixed

- A MongoDB URL set after the first run was ignored, because the file written on first run said `database.driver: memory`. That file now leaves the driver empty, so a URL selects `mongo`. Files written by 0.1.0 and 0.1.1 still say `memory`; see [Configuration](docs/configuration.md#storage-drivers).
- A `database.url` ignored by the memory driver now gives a warning at start.
- Unknown keys in the config file and unknown `MASTERSERVER_*` variables were ignored silently. Each now gives a warning at start.
- `setup` offered and saved values from environment variables and `-p`. It now works on the config file and the defaults only, and after saving it names each `MASTERSERVER_*` variable that overrides the file.
- When only `-p` or an environment variable made the config invalid, the server ran a setup that could not fix it. It now exits with an error that says so.
- The `-p` help showed a default of 27010 that was not applied. It now shows none.
- After a registration with a bad challenge, a sender that asked for its challenge in the Xash3D FWGS form got the new challenge without its echo number. It now gets the 14-byte reply with the number, for up to 1 minute after its request.

### Changed

- `server refreshed` is logged at debug level, not on every heartbeat at info level.
- `server quit` is logged at info level only when a listed server was removed, and at debug level otherwise.
- The licence names jbltx as the copyright holder, from 2020.

## [0.1.1] - 2026-12-19

### Added

- The manual under [docs/](docs/README.md).
- An example config file and a systemd unit under `examples/`.
- A `Dockerfile`.
- Runnable examples for the Go packages.
- A link-time version override, for builds without git data.

### Changed

- The README is shorter and points to the manual.

## [0.1.0] - 2026-12-18

The first release.

### Added

- A storage interface with a `memory` driver, the new default, and a `mongo` driver. The `nomongo` build tag leaves MongoDB out of the binary. ([#2](https://github.com/jbltx/master-server/pull/2))
- The `client` package and the `master-server client` subcommand, which lists servers and registers a sample server. ([#2](https://github.com/jbltx/master-server/pull/2))
- The `setup` subcommand, `MASTERSERVER_*` environment variables, and a default config file written with modes `0700` and `0600`. ([#2](https://github.com/jbltx/master-server/pull/2))
- Every list filter key, including `nor`, `nand`, `collapse_addr_hash`, `appid`, `gametype`, `gamedata`, `name_match` and `gameaddr`, with limits on filter size. ([#3](https://github.com/jbltx/master-server/pull/3))
- Golden tests that pin the wire format to open-source implementations. ([#3](https://github.com/jbltx/master-server/pull/3))
- Rate limiting per IPv4 address and in total, set by `ratelimit.persecond`, `ratelimit.burst` and `ratelimit.global`. ([#3](https://github.com/jbltx/master-server/pull/3))
- A read-only status page with counters, as HTML and JSON, set by `dashboard.port` and `dashboard.host`. ([#3](https://github.com/jbltx/master-server/pull/3))
- The `pagesize` key, with a default of 231 servers per reply. ([#3](https://github.com/jbltx/master-server/pull/3))
- Release binaries for Linux, macOS and Windows on amd64 and arm64, with and without MongoDB, and a checksum file. They are built from a clean tree, so the version they print is exact. ([#3](https://github.com/jbltx/master-server/pull/3), [#4](https://github.com/jbltx/master-server/pull/4))

### Changed

- The server, client and wire format were rewritten on one `valve` package. ([#2](https://github.com/jbltx/master-server/pull/2))
- The `host` key sets the IPv4 listen address and replaces `domain`, which is now ignored with a warning. ([#3](https://github.com/jbltx/master-server/pull/3))
- The default heartbeat expiration went from 300 to 600 seconds. ([#2](https://github.com/jbltx/master-server/pull/2))

### Fixed

- Server lists returned `0.0.0.0` for every server, and addresses differing only in the last octet collided. ([#2](https://github.com/jbltx/master-server/pull/2))
- Short or malformed packets and database errors stopped the process. ([#2](https://github.com/jbltx/master-server/pull/2))
- Quit packets never matched, and list paging used the sender's address instead of the seed. ([#2](https://github.com/jbltx/master-server/pull/2))
- The server answers the Xash3D challenge request that carries a number to echo. ([#3](https://github.com/jbltx/master-server/pull/3))
- The first run could not write its config file, and a cancelled setup was saved anyway. ([#2](https://github.com/jbltx/master-server/pull/2))

[0.1.3]: https://github.com/jbltx/master-server/releases/tag/v0.1.3
[0.1.2]: https://github.com/jbltx/master-server/releases/tag/v0.1.2
[0.1.1]: https://github.com/jbltx/master-server/releases/tag/v0.1.1
[0.1.0]: https://github.com/jbltx/master-server/releases/tag/v0.1.0
