# Configuration

This page describes how `master-server` finds its settings: the config file, environment variables, command-line flags and the interactive `setup` command. It also lists every key, the validation errors and the storage drivers.

## The config file

### Where it is read from

Without `-c`, the server looks for `config.yaml` in this order and reads the first one that exists:

1. `~/.master-server/config.yaml`
2. `config.yaml` in the directory of the executable

With `-c <file>` (or `--config-file`), only that file is read, and it must exist:

```text
error: config file nope.yaml: stat nope.yaml: no such file or directory
```

### The file written on first run

When no file is found and `-c` is not given, the server writes the defaults to `~/.master-server/config.yaml`, creating the directory with mode `0700` and the file with mode `0600`. The modes are strict because the file can hold a MongoDB connection string with a password. If the file cannot be written, the server prints a warning and runs with the defaults:

```text
warning: could not write the default config file: <reason>
```

The file written holds the defaults only, not values from flags or environment variables. It leaves `database.driver` empty, so a `database.url` set later, in the file or with `MASTERSERVER_DATABASE_URL`, selects `mongo`; see [Storage drivers](#storage-drivers). When the program finds no home directory, it prints `warning: no home directory, running with the default config`.

### A full example

This is the file written on first run. Every key is at its default, except `database.driver`, which is left empty.

```yaml
port: 27010
host: 0.0.0.0
heartbeatexpiration: 600
challengeexpiration: 30
pagesize: 231
ratelimit:
    persecond: 10
    burst: 60
    global: 5000
dashboard:
    port: 0
    host: 127.0.0.1
database:
    driver: ""
    url: ""
    name: ""
```

A commented copy is in [examples/config.yaml](../examples/config.yaml).

## Key reference

| Key | Type | Default | Valid values | Effect |
| --- | --- | --- | --- | --- |
| `port` | integer | `27010` | 1 to 65535 | UDP port the master server listens on. |
| `host` | string | `0.0.0.0` | an IPv4 address literal | Address the UDP server listens on. `0.0.0.0` means every interface. Hostnames are not accepted. |
| `heartbeatexpiration` | integer | `600` | greater than 0 | Seconds after its last registration that a game server is dropped from the list. |
| `challengeexpiration` | integer | `30` | greater than 0 | Seconds a challenge number stays valid. |
| `pagesize` | integer | `231` | 1 to 231 | Servers per list reply. |
| `ratelimit.persecond` | number | `10` | 0 or more | Datagrams per second accepted from one IPv4 address. `0` turns this limit off. |
| `ratelimit.burst` | integer | `60` | 1 or more when `ratelimit.persecond` is above 0, else 0 or more | Datagrams one address may send at once. |
| `ratelimit.global` | number | `5000` | 0 or more | Datagrams per second accepted from all senders together. `0` turns this limit off. |
| `dashboard.port` | integer | `0` | 0 to 65535 | TCP port of the status page. `0` turns the page off. |
| `dashboard.host` | string | `127.0.0.1` | an IP address literal (IPv4 or IPv6) | Address the status page listens on. An IPv4 address listens on IPv4 only, and an IPv6 address on IPv6 only. Checked only when `dashboard.port` is not 0. |
| `database.driver` | string | empty | `memory`, `mongo`, or empty | Storage driver. Empty means `mongo` when `database.url` is set and `memory` otherwise. Case and surrounding spaces are ignored. See [Storage drivers](#storage-drivers). |
| `database.url` | string | empty | a MongoDB connection string | Used by the `mongo` driver. |
| `database.name` | string | empty | a database name | Used by the `mongo` driver. |

Keys are not case-sensitive. A key the program does not know, for example a misspelled one, is ignored; see [Unknown keys and variables](#unknown-keys-and-variables).

[Operations](operations.md#rate-limiting) explains how to choose the rate limits, and [Operations](operations.md#expiry) the two expirations.

## Environment variables

Every key can be set with an environment variable. The name is `MASTERSERVER_`, then the key in upper case with dots replaced by underscores. This works with or without a config file.

| Key | Variable |
| --- | --- |
| `port` | `MASTERSERVER_PORT` |
| `host` | `MASTERSERVER_HOST` |
| `heartbeatexpiration` | `MASTERSERVER_HEARTBEATEXPIRATION` |
| `challengeexpiration` | `MASTERSERVER_CHALLENGEEXPIRATION` |
| `pagesize` | `MASTERSERVER_PAGESIZE` |
| `ratelimit.persecond` | `MASTERSERVER_RATELIMIT_PERSECOND` |
| `ratelimit.burst` | `MASTERSERVER_RATELIMIT_BURST` |
| `ratelimit.global` | `MASTERSERVER_RATELIMIT_GLOBAL` |
| `dashboard.port` | `MASTERSERVER_DASHBOARD_PORT` |
| `dashboard.host` | `MASTERSERVER_DASHBOARD_HOST` |
| `database.driver` | `MASTERSERVER_DATABASE_DRIVER` |
| `database.url` | `MASTERSERVER_DATABASE_URL` |
| `database.name` | `MASTERSERVER_DATABASE_NAME` |

Precedence, from highest to lowest: command-line flag, environment variable, config file, default. Only `port` has a flag. For example, with `port: 37030` in the file, `MASTERSERVER_PORT=37031` and `-p 37032`, the server listens on 37032.

A variable set to an empty value is ignored.

## Unknown keys and variables

The server warns about each key in the config file that it does not know, and about each `MASTERSERVER_*` variable that matches no key. Nested keys are shown with dots and in lower case. A known key in another case, such as `Port`, is not unknown. The server still starts.

```text
warning: config.yaml: unknown key database.nme is ignored
warning: unknown environment variable MASTERSERVER_PROT is ignored
```

The `domain` key of old files has its own warning; see [Upgrading from an older config file](#upgrading-from-an-older-config-file). Variables that start with `MASTERSERVER_TEST_` are used by the tests and are not reported.

## Command-line flags

### `master-server`

| Flag | Default | Effect |
| --- | --- | --- |
| `-p`, `--port` | none | UDP port to listen on. Overrides `MASTERSERVER_PORT` and the file when given. Without the flag, the configured port is used. |
| `-c`, `--config-file` | none | Config file to read. It must exist. Turns off the search and the first-run file. |
| `-v`, `--verbose` | off | Log at debug level. See [Operations](operations.md#logs). |
| `--version` | | Print the version and exit. |
| `-h`, `--help` | | Print help and exit. |

The server stops on SIGINT (Ctrl-C) or SIGTERM.

### `master-server setup`

| Flag | Effect |
| --- | --- |
| `-c`, `--config-file` | File to read the starting values from and to save to. It must exist. |

`setup` has no `-p` flag.

### `master-server client`

The client takes `--timeout` and never reads the config file. See [Client](client.md).

## Interactive setup

`master-server setup` asks a few questions and saves the answers to the config file. It needs a terminal.

It saves to the `-c` file, or the file found by the search, or `~/.master-server/config.yaml`. It loads the config file and the defaults, and offers them as the default answers. Environment variables and `-p` are not read: they are not offered and not saved. When no file exists yet, loading writes the default file first.

The questions, in order:

| Prompt | Checked |
| --- | --- |
| `Port to listen on (the -p flag overrides it)` | an integer from 1 to 65535 |
| `Listen address` | an IPv4 address literal |
| `Status page port (0 to turn it off)` | an integer from 0 to 65535 |
| `Storage driver` | a choice of `memory` or `mongo` |
| `MongoDB URL` (only for `mongo`) | not empty |
| `MongoDB database name` (only for `mongo`) | not empty |

A wrong answer shows the error and asks again. Setup does not ask for `dashboard.host`, the expirations, the page size or the rate limits; edit the file for those. It keeps their current values, except that an expiration of 0 or less is replaced by its default, and so is a `ratelimit.burst` below 1 when `ratelimit.persecond` is above 0.

After the last answer, the whole config is validated, then written with mode `0600` and setup prints:

```text
Configuration saved to /home/you/.master-server/config.yaml.
```

The file holds every key. Then, for each `MASTERSERVER_*` variable that is set and matches a key, setup prints a note, because that variable still takes precedence over the file:

```text
Note: MASTERSERVER_PORT is set in the environment and overrides the config file.
```

Ctrl-C at any prompt prints `Setup cancelled.`, saves nothing and exits with status 0.

Without a terminal, the first prompt fails and setup exits with status 1 and `error: interactive setup: EOF`.

### When the server runs setup by itself

When the configuration is invalid, the server prints the reason. Then:

- If the config file and the defaults are valid, the invalid value comes from `-p` or an environment variable, which setup does not edit. The server exits with status 1, in a terminal or not:

  ```text
  Invalid configuration: config: port must not be 0
  error: invalid configuration from the -p flag or MASTERSERVER_* environment variables; setup cannot fix it, change or unset them
  ```

- Otherwise, if standard input is a terminal, it starts the interactive setup. When setup saves the file, it prints `Start master-server again to use it.` and exits with status 0 without serving. Start it again. When you cancel setup with Ctrl-C, it prints `Setup cancelled.`, saves nothing and exits with status 1 and `error: setup cancelled; the configuration is still invalid`.
- Otherwise, for example under systemd or in a container, it exits with status 1:

```text
Invalid configuration: config: port must not be 0
error: invalid configuration; run master-server setup in a terminal or fix the config file
```

## Validation errors

The server checks the configuration at start and stops at the first invalid value. Each line below follows `Invalid configuration: `.

| Message | Meaning |
| --- | --- |
| `config: port must not be 0` | Set `port` from 1 to 65535. |
| `config: host must not be empty` | Set `host`, for example `0.0.0.0`. |
| `config: host "example.com" is not an IP address literal (hostnames are not accepted)` | `host` must be an address, not a name. |
| `config: host "::1" is not an IPv4 address; the server is IPv4 only` | The UDP server cannot listen on IPv6. |
| `config: heartbeat expiration must be positive, got 0` | Set `heartbeatexpiration` above 0. |
| `config: challenge expiration must be positive, got -1` | Set `challengeexpiration` above 0. |
| `config: pagesize must be between 1 and 231, got 500` | Set `pagesize` from 1 to 231. |
| `config: ratelimit.persecond must not be negative, got -1` | Use 0 to turn the limit off. |
| `config: ratelimit.burst must not be negative, got -1` | Use 0 or more. |
| `config: ratelimit.burst must be at least 1 when ratelimit.persecond is set, got 0` | Use 1 or more, or set `ratelimit.persecond` to 0 to turn the per-address limit off. |
| `config: ratelimit.global must not be negative, got -1` | Use 0 to turn the limit off. |
| `config: dashboard.host must be an IP address literal, got "localhost"` | Only checked when `dashboard.port` is not 0. Use `127.0.0.1`, not `localhost`. |
| `config: the mongo driver requires both a database URL and a database name` | Set `database.url` and `database.name`. |
| `config: unknown database driver "redis" (want "memory" or "mongo")` | Fix `database.driver`. |

A value of the wrong type stops the server before validation, without running setup. For example `port: abc` gives:

```text
error: decode config: decoding failed due to the following error(s):

'Port' cannot parse value as 'uint16': strconv.ParseUint: invalid syntax
```

A file that is not valid YAML gives `error: read config file <file>: <reason>`.

## Upgrading from an older config file

Files written by versions before 0.1.0 still load:

- The `domain` key is ignored. The server prints a warning and listens on `host`, which defaults to `0.0.0.0`:

  ```text
  warning: old.yaml: the domain key is no longer used; host sets the listen address (default 0.0.0.0)
  ```

- Older versions wrote `dashboard.port: 3000`. Such a file turns the status page on, on port 3000, listening on `127.0.0.1`, since it has no `dashboard.host`. Set `dashboard.port: 0` to turn it off.
- Keys a file does not have, such as `pagesize` and `ratelimit`, take their defaults.

- Until 0.1.2, `ratelimit.burst: 0` with `ratelimit.persecond` above 0 was accepted and acted as a burst of 1. Since 0.1.3 such a file is invalid; set `burst` to 1 or more.
- Unknown keys get a warning since 0.1.2; see [Unknown keys and variables](#unknown-keys-and-variables).
- Files written on first run by 0.1.0 and 0.1.1 say `database.driver: memory`. With such a file, a `database.url` is ignored, with a warning; see [Storage drivers](#storage-drivers). Remove the `driver` line, or set it to `mongo`, to use MongoDB.

To rewrite an old file with every current key and without `domain`, run `master-server setup` and accept the answers.

## Storage drivers

| Driver | Keeps data | Needs |
| --- | --- | --- |
| `memory` | in the process; lost when it stops | nothing |
| `mongo` | in MongoDB, in the collections of `database.name` | `database.url` and `database.name` |

When `database.driver` is absent or empty everywhere, the driver is `mongo` if `database.url` is set and `memory` otherwise. The file written on first run leaves it empty, so a URL set later, in the file or in `MASTERSERVER_DATABASE_URL`, selects `mongo`.

**To use MongoDB, set `database.driver: mongo` explicitly** anyway, together with `database.url` and `database.name`, or set `MASTERSERVER_DATABASE_DRIVER=mongo`. Some files pin `memory`: files written on first run by 0.1.0 and 0.1.1, a file saved by `setup` with the memory driver, and [examples/config.yaml](../examples/config.yaml). With such a file, a URL is ignored and the server uses `memory`. It starts, and prints:

```text
warning: database.url is set but database.driver is memory, so the URL is ignored; set database.driver to mongo to use MongoDB
```

### Building without MongoDB

The `nomongo` build tag leaves the MongoDB driver and its dependencies out of the binary:

```sh
go install -tags nomongo github.com/jbltx/master-server@latest
```

The release page also has `master-server-nomongo_...` archives built this way. Such a binary only has the `memory` driver. Given a `mongo` config, it exits with:

```text
error: store: unknown driver "mongo" (registered: memory); this binary was built with -tags nomongo, rebuild it without that tag to use MongoDB
```

## See also

- [Getting started](getting-started.md)
- [Operations](operations.md)
- [Deployment](deployment.md)
- [examples/config.yaml](../examples/config.yaml)
