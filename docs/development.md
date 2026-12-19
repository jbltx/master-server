# Development

This page covers building and testing the project, the checks CI runs, the repository layout, the conventions in the code, and how releases are made. It is for contributors.

## Requirements

- Go, at the version in [`go.mod`](../go.mod) (`go 1.27`).
- Git.
- For the MongoDB tests only: a MongoDB server you can reach. CI uses the `mongo:8` image.

## Clone and build

```sh
git clone https://github.com/jbltx/master-server.git
cd master-server
go build ./...
go build -o master-server .
```

Build without the MongoDB driver. The binary is smaller and does not link the MongoDB client library; only the `memory` driver is available:

```sh
go build -tags nomongo -o master-server .
```

A build from a clone has no module version, so `--version` prints `dev`. To stamp a version, set `buildVersion` at link time:

```sh
go build -ldflags "-X github.com/jbltx/master-server/cmd.buildVersion=v0.1.3" -o master-server .
```

The [`Dockerfile`](../Dockerfile) does this with its `VERSION` build argument. Release binaries do not need it: they are built from the tag, and Go reads the version from the build info. See [deployment](deployment.md) for the container and the systemd service.

When you run a build by hand, remember that the command writes `~/.master-server/config.yaml` on its first run if no config file exists. Pass `-c <file>` to use another file. See [getting started](getting-started.md).

## Running tests

Unit tests, with and without the race detector:

```sh
go test ./...
go test -race ./...
```

Both build modes. Run both before you push; CI does:

```sh
go test -race ./...
go test -race -tags nomongo ./...
```

### MongoDB tests

The tests in [`store/mongo/mongo_test.go`](../store/mongo/mongo_test.go) (`TestConformance` and `TestTTLUpdate`) are skipped unless `MASTERSERVER_TEST_MONGO_URL` is set. Each run creates databases named `masterserver_test_<random hex>` and drops them at the end.

```sh
MASTERSERVER_TEST_MONGO_URL=mongodb://127.0.0.1:27017 go test -race ./store/mongo/
```

### End-to-end test

[`e2e_test.go`](../e2e_test.go) builds the binary with `go build`, runs it with a temporary home directory and config file, drives it with the `client` subcommand, and stops it with `SIGINT`. It is skipped on Windows. Skip it with `-short`:

```sh
go test -short ./...
```

### Fuzzing

Six fuzz targets are in [`valve/fuzz_test.go`](../valve/fuzz_test.go), and `FuzzHandle`, which feeds arbitrary datagrams to the server's packet handler, is in [`server/server_test.go`](../server/server_test.go). Run one at a time:

```sh
go test -run '^$' -fuzz '^FuzzParseListRequest$' -fuzztime 1m ./valve/
go test -run '^$' -fuzz '^FuzzParseListResponse$' -fuzztime 1m ./valve/
go test -run '^$' -fuzz '^FuzzParseRegistration$' -fuzztime 1m ./valve/
go test -run '^$' -fuzz '^FuzzParseChallengeResponse$' -fuzztime 1m ./valve/
go test -run '^$' -fuzz '^FuzzParseChallengeRequest$' -fuzztime 1m ./valve/
go test -run '^$' -fuzz '^FuzzParseFilter$' -fuzztime 1m ./valve/
go test -run '^$' -fuzz '^FuzzHandle$' -fuzztime 1m ./server/
```

A failing input is saved under `testdata/fuzz/<target>/` in the package directory. Commit it with the fix so it stays a regression test.

### Examples

The `Example` functions in `example_test.go` files run as tests and appear on pkg.go.dev. [Library](library.md) copies its code from them; when you change one, update the page.

```sh
go test -run '^Example' ./valve/ ./client/ ./server/ ./store/
```

## Checks CI runs

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs on pushes to `develop` and on pull requests.

| Job | Steps |
| --- | --- |
| `test` | `gofmt -l .` must print nothing; `go vet ./...`; `go build ./...`; `go test -race ./...` with a `mongo:8` service and `MASTERSERVER_TEST_MONGO_URL` set, so the MongoDB tests run. |
| `nomongo` | `go vet -tags nomongo ./...`; `go build -tags nomongo ./...`; `go test -race -tags nomongo ./...`; `go list -deps -tags nomongo .` must not list `mongo-driver`. |
| `deploy-examples` | Builds the Docker image with `VERSION=ci` and checks that `--version` prints `master-server version ci`; installs the binary and `examples/config.yaml` under `/usr/local/bin` and `/etc/master-server`; runs `systemd-analyze verify` on `examples/master-server.service` and fails on a non-zero exit or any line naming that unit. |

To run the same checks locally, without MongoDB:

```sh
gofmt -l .
go vet ./... && go vet -tags nomongo ./...
go test -race ./... && go test -race -tags nomongo ./...
go list -deps -tags nomongo . | grep mongo-driver
```

The last command must print nothing.

## Repository layout

```text
.
├── main.go            entry point, calls cmd.Execute
├── Dockerfile         container image build
├── .dockerignore      files kept out of the image build
├── CHANGELOG.md       release notes
├── e2e_test.go        end-to-end test of the built binary
├── cmd/               command line: config loading, setup, serve, client subcommand
├── config/            Config struct, defaults and validation
├── client/            UDP client and the interactive REPL
├── server/            UDP master server, rate limiter, counters
├── status/            read-only HTTP status page
├── store/             Store interface and driver registry
│   ├── memory/        in-process driver
│   ├── mongo/         MongoDB driver, empty with -tags nomongo
│   └── storetest/     conformance suite for drivers
├── valve/             wire format and filters, golden and fuzz tests
├── docs/              this manual
├── examples/          example config.yaml and systemd unit, checked by tests and CI
└── .github/workflows/ CI and release workflows
```

## Conventions

These are visible in the code:

- Every exported name has a doc comment that starts with its name. Each package has a package comment.
- Errors are wrapped with `fmt.Errorf("...: %w", err)`. Errors from the library packages start with the package name, for example `valve:`, `server:`, `client:`, `mongo:`.
- Logging uses `log/slog`. Libraries take a `*slog.Logger` and default to `slog.Default()`. Per-packet problems are logged at debug level; store errors at error level.
- `valve` does no I/O.
- Data from the network is bounded: the read buffer, the filter limits, the queue sizes, the rate limiter table.
- Tests that need time use an injected clock where they can (`now func() time.Time` in the memory driver, the rate limiter and the status page).
- Code is formatted with `gofmt`.
- New dependencies need a reason. The MongoDB client is optional through the `nomongo` tag for this reason.

## Adding things

### A filter key

1. [`valve/filter.go`](../valve/filter.go): add a `condKind`, parse the key in `parseCondition`, and evaluate it in `matcher.one`.
2. If the key needs a field the registration does not carry yet, add it to `ServerInfo`, `ParseRegistration` and `MarshalRegistration` in [`valve/challenge.go`](../valve/challenge.go), and to `infoDoc` in [`store/mongo/mongo.go`](../store/mongo/mongo.go).
3. Tests: add cases to `TestFilter` in [`valve/filter_test.go`](../valve/filter_test.go), a seed to `FuzzParseFilter`, and round-trip cases to `TestParseRegistration` if you added a field. If a source exists for the key, add a golden test that names the project and file.
4. Document it in [filters](filters.md), and in the [registration keys](protocol.md#registration-keys) table if you added a field.

### A config key

1. Add the field to `Config` in [`config/config.go`](../config/config.go).
2. Set its default in `NewDefaultConfig` in [`config/default.go`](../config/default.go). If it mirrors a `server` constant, use the constant; `TestDefaultsMatchServer` checks the existing ones.
3. In [`cmd/config.go`](../cmd/config.go), add the key to `configKeys` and a `v.SetDefault` line in `loadConfig`. `configKeys` sets which `MASTERSERVER_*` variables are read and which file keys load without an unknown-key warning.
4. Check the value in `Config.Validate`, with a case in `TestValidate` in [`config/config_test.go`](../config/config_test.go).
5. If the setup should ask for it, change `setupDefaults`, `applySetup` and `askSetup` in [`cmd/setup.go`](../cmd/setup.go).
6. Use it in `serve` in [`cmd/root.go`](../cmd/root.go).
7. Add loading tests in [`cmd/config_test.go`](../cmd/config_test.go), and the key to `TestDefaultConfigFileContents`.
8. Update [`examples/config.yaml`](../examples/config.yaml): `TestExampleConfigHasEveryKey` and `TestExampleConfigIsDefault` in [`cmd/examples_test.go`](../cmd/examples_test.go) check that it has every key and equals the defaults.
9. Document it in [configuration](configuration.md).

### A store driver

1. Write a package that implements `store.Store` and calls `store.Register` from `init`. See [library](library.md#write-a-store-driver).
2. Run `storetest.Run` against it in a test.
3. To make it available in the command, add a blank import in [`cmd/drivers.go`](../cmd/drivers.go), or in a new file with a build tag like [`cmd/drivers_mongo.go`](../cmd/drivers_mongo.go) if it pulls in a large dependency.
4. Add a driver name constant in [`config/config.go`](../config/config.go) and accept it in `Config.Validate`, which rejects unknown drivers.
5. Document it in [configuration](configuration.md).

## Releasing

[`.github/workflows/release.yml`](../.github/workflows/release.yml) runs on a pushed `v*` tag and on a manual run (`workflow_dispatch`).

| Job | What it does |
| --- | --- |
| `test` | `go vet` and `go test -race`, in both build modes. |
| `build` | Builds `master-server` and `master-server-nomongo` for linux, darwin and windows on amd64 and arm64, with `CGO_ENABLED=0`, `-trimpath` and `-ldflags "-s -w"`. Packs each with `LICENSE` and `README.md` (`.tar.gz`, or `.zip` for Windows), writes `checksums.txt`, and uploads them as the `release-files` artifact. |
| `publish` | Only for a pushed tag. Creates the GitHub release with generated notes and the files. A tag with a `-` in it, such as `v0.2.0-rc.1`, makes a prerelease. |

- On a tag, archive names use the version without the `v`. On a manual run, they use the short commit hash.
- Binaries must be built from a clean tree, or Go stamps `+dirty` into the version. The `build` job fails if `git status --porcelain` prints anything before the build, and fails if `master-server --version` contains `+dirty`. On a tag, it also checks that the output is `master-server version <tag>`.
- A manual run is a dry run: it tests and builds everything and uploads the artifact, but publishes nothing.

Steps:

1. Merge everything into `develop`, and update [`CHANGELOG.md`](../CHANGELOG.md).
2. Run the workflow by hand on `develop` and check that it passes.
3. Tag the release commit on `develop` and push the tag:

   ```sh
   git checkout develop
   git pull
   git tag -a v0.1.3 -m "v0.1.3"
   git push origin v0.1.3
   ```

4. Check the release page and the archives.

A pushed version tag is permanent on the Go module proxy: once a module version is fetched, the proxy keeps it, even if you delete or move the tag. Do the dry run first, and never reuse a version number.

## See also

- [Architecture](architecture.md)
- [Library](library.md)
- [Protocol](protocol.md)
- [Configuration](configuration.md)
- [Changelog](../CHANGELOG.md)
