# Changelog

All notable changes to this project are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses [Semantic Versioning](https://semver.org/).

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

[0.1.1]: https://github.com/jbltx/master-server/releases/tag/v0.1.1
[0.1.0]: https://github.com/jbltx/master-server/releases/tag/v0.1.0
