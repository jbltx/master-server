# Client

This page describes the `client` subcommand: a small interactive client that lists servers from a master server and can register a sample game server. It is meant for testing a master server, yours or another one.

## Synopsis

```sh
master-server client <host:port> [--timeout 3s]
```

- `<host:port>` is the master server's IPv4 address or host name, and UDP port. It is required.
- `--timeout` is how long to wait for each reply, as a Go duration (`500ms`, `3s`, `1m`). The default is `3s`. A request with no reply is sent once more, so a request can take up to twice the timeout before it fails.

The client never reads or writes the config file, so it does not need one and does not create `~/.master-server`.

## Commands

The client prints a `>> ` prompt and reads one command per line from standard input. Commands are not case-sensitive. An empty line does nothing.

| Command | Sends | Prints |
| --- | --- | --- |
| `LIST [filter]` | list requests for all regions, with the optional [filter](filters.md), one per page until the last page | one `ip:port` per line, then `N servers` |
| `JOIN` | a challenge request, then a registration of the sample server below | `registered <local address>` |
| `QUIT` | a quit packet for this socket's server | `quit sent for <local address>` |
| `HELP` | nothing | the list of commands |
| `STOP` | nothing | nothing; the client exits |
| end of input | nothing | an empty line; the client exits |

Any other word prints `unknown command "FOO", type HELP`.

```text
>> HELP
commands:
  LIST [filter]  list servers in every region, optionally filtered
  JOIN           register this socket as a sample cstrike server
  QUIT           tell the master this socket's server is shutting down
  HELP           show this help
  STOP           exit
```

### LIST

`LIST` follows the pages of the reply until the master server marks the last one, then prints every address. The text after `LIST` is sent as the filter, as typed:

```text
>> LIST \gamedir\cstrike
127.0.0.1:53249
1 servers
```

### JOIN

`JOIN` makes the client act as a game server. It asks for a challenge, then sends a registration that carries it. The master server identifies the game server by the client's own socket address, which `JOIN` prints. The master server sends no acknowledgement, so `registered` only means the packets were sent. Check with `LIST` or the server's log.

The registration describes this fixed sample server:

| Key | Value |
| --- | --- |
| `protocol` | `7` |
| `challenge` | the number received |
| `players` | `1` |
| `max` | `4` |
| `bots` | `0` |
| `gamedir` | `cstrike` |
| `map` | `de_dust` |
| `password` | `0` |
| `os` | `l` (Linux) |
| `lan` | `0` |
| `region` | `255` (all regions) |
| `type` | `d` (dedicated) |
| `secure` | `0` |
| `version` | `1.0.0.28` |
| `product` | `cstrike` |

It sends no `appid`, `gametype`, `gamedata` or `name`. The client cannot register other values; use the [library](library.md) for that.

The sample server stays listed after the client exits, until it expires (`heartbeatexpiration`, 600 seconds by default), unless you send `QUIT` first.

### QUIT

`QUIT` tells the master server that the game server at this socket's address is shutting down. The master server removes it and sends no reply. `quit sent` is printed whether or not the server was registered.

## Exit behaviour

The client exits on `STOP` or at the end of input (Ctrl-D). Ctrl-C or SIGTERM stops it at once, at the prompt or during a request. A command fails when `LIST`, `JOIN` or `QUIT` returns an error, which prints `error: ...`, or when it is unknown, which prints `unknown command ...`. The client then carries on with the next command. `HELP`, empty lines and `STOP` never fail.

| Exit status | When |
| --- | --- |
| 0 | `STOP` or end of input, and no command failed. |
| 1 | `STOP` or end of input after at least one failed command, or the client cannot start. |
| 130 | Ctrl-C or SIGTERM stopped the client. |

After failed commands, the client prints `error: client: one or more commands failed` on standard error as it exits. When the client cannot start, for example when the address does not resolve, it prints the reason:

```text
error: client: resolve "nosuch.invalid:1": lookup nosuch.invalid: no such host
```

## Using it in scripts

The client reads standard input, so you can pipe commands into it:

```sh
printf '%s\n' 'JOIN' 'LIST \gamedir\cstrike' 'QUIT' 'LIST' | master-server client 127.0.0.1:27010
```

```text
>> registered 127.0.0.1:64768
>> 127.0.0.1:64768
1 servers
>> quit sent for 127.0.0.1:64768
>> 0 servers
>> 
```

The prompt is still printed, before each result. Use `printf '%s\n'` or a quoted heredoc, so the shell does not change the backslashes in filters. The exit status is 1 when any command failed, so a script can check it. Look for `error:` and `unknown command` lines in the output to see which commands failed.

All commands in one run share one socket, so `JOIN` and `QUIT` act on the same game server.

## Timeouts and errors

When no reply comes after the request and one retry, the command prints:

```text
>> error: client: list page 1: client: no reply from master server after 2 attempts: read udp4 127.0.0.1:54362->127.0.0.1:27010: i/o timeout
```

For `JOIN`, the message starts with `error: client: register: client: challenge:`.

Usual causes:

- The master server is not running, or listens on another address or port. On the same machine, a closed port often gives an immediate error instead of a timeout:

  ```text
  >> error: client: list page 1: client: receive: read udp4 127.0.0.1:50326->127.0.0.1:27010: read: connection refused
  ```

- The master server dropped the requests because of its rate limit. Its `rate_limited` or `global_limited` counter grows, and it logs `datagrams dropped`. Wait a few seconds and try again. See [Operations](operations.md#rate-limiting).
- A firewall drops the UDP traffic in either direction.

## See also

- [Filters](filters.md)
- [Getting started](getting-started.md)
- [Operations](operations.md#troubleshooting)
- [Library](library.md)
