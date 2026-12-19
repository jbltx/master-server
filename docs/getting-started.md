# Getting started

This page takes you from nothing to a running master server with one registered game server, in about ten minutes. It uses only the `master-server` binary and `curl`.

## What a master server does

A master server keeps a list of game servers. Game servers register with it over UDP and send a heartbeat now and then to stay listed. Game clients ask it for the list, optionally filtered, and then talk to the game servers directly.

`master-server` speaks Valve's legacy [Master Server Query Protocol](https://developer.valvesoftware.com/wiki/Master_Server_Query_Protocol). The same binary holds the server and a small interactive client.

## Install

Download the archive for your system from the [releases page](https://github.com/jbltx/master-server/releases) and check it against `checksums.txt`:

```sh
shasum -a 256 -c checksums.txt --ignore-missing
```

Or build it with Go (the version named in [go.mod](../go.mod)):

```sh
go install github.com/jbltx/master-server@latest
```

Check that it runs:

```sh
master-server --version
```

```text
master-server version v0.1.1
```

## First run

Start the server:

```sh
master-server
```

```text
time=2026-12-19T16:20:04.308-05:00 level=INFO msg="master server listening" addr=0.0.0.0:27010
```

It listens on UDP port 27010 on every interface and logs to standard error. It runs in the foreground until you stop it.

On this first run there was no config file, so the server wrote the defaults to `~/.master-server/config.yaml`. The directory has mode `0700` and the file `0600`, because the file can hold database credentials:

```sh
ls -la ~/.master-server
```

```text
drwx------  3 you  staff   96 Dec 19 16:20 .
drwxr-xr-x  3 you  staff   96 Dec 19 16:20 ..
-rw-------  1 you  staff  246 Dec 19 16:20 config.yaml
```

[Configuration](configuration.md) explains every key in it.

## Register a game server

Leave the server running. In a second terminal, start the client and type `JOIN`:

```sh
master-server client 127.0.0.1:27010
```

```text
>> JOIN
registered 127.0.0.1:53249
```

`JOIN` makes the client act as a game server: it asks for a challenge, then sends a registration for a sample Counter-Strike server. The master server identifies a game server by the address of the socket that registered it, here `127.0.0.1:53249`. The server terminal shows:

```text
time=2026-12-19T16:20:05.326-05:00 level=INFO msg="server registered" endpoint=127.0.0.1:53249 gamedir=cstrike map=de_dust
```

## List servers

In the same client session, type `LIST`, then a filtered `LIST`:

```text
>> LIST
127.0.0.1:53249
1 servers
>> LIST \gamedir\cstrike
127.0.0.1:53249
1 servers
>> LIST \map\de_inferno
0 servers
```

The filter `\gamedir\cstrike` keeps servers running the `cstrike` game directory. `\map\de_inferno` matches nothing, because the sample server runs `de_dust`. [Filters](filters.md) lists every filter key.

Type `STOP` to leave the client. The registered server stays listed until it expires, 600 seconds after its last heartbeat by default. `QUIT` removes it at once.

## Turn on the status page

The status page is off by default. Stop the server with Ctrl-C, then start it again with a status page port. An environment variable is enough for a test:

```sh
MASTERSERVER_DASHBOARD_PORT=8080 master-server
```

```text
time=2026-12-19T16:31:00.297-05:00 level=INFO msg="master server listening" addr=0.0.0.0:27010
time=2026-12-19T16:31:00.299-05:00 level=INFO msg="status page listening" addr=127.0.0.1:8080
```

The server keeps its list in memory, so the restart emptied it. Register again: start a new client, type `JOIN`, then `STOP`. A new client has a new socket, so the address differs from before:

```text
>> JOIN
registered 127.0.0.1:63670
```

Then read the status as JSON:

```sh
curl http://127.0.0.1:8080/api/status
```

```json
{
  "version": "v0.1.1",
  "started_at": "2026-12-19T21:31:00Z",
  "uptime_seconds": 1,
  "stats": {
    "received": 2,
    "rate_limited": 0,
    ...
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
        "endpoint": "127.0.0.1:63670",
        "name": "",
        "gamedir": "cstrike",
        "map": "de_dust",
        "players": 1,
        "max": 4,
        ...
        "last_heartbeat": "2026-12-19T21:31:01Z"
      }
    ]
  }
}
```

Open `http://127.0.0.1:8080/` in a browser for the same data as HTML. The page only listens on `127.0.0.1` unless you change `dashboard.host`. [Operations](operations.md) describes every field.

## Stop the server

Press Ctrl-C in the server terminal. The server also stops on SIGTERM. It exits with status 0. With the default `memory` storage driver, the list of servers is lost.

## Next steps

- Write your settings to the config file, or run `master-server setup`: see [Configuration](configuration.md).
- Run it as a service: see [Deployment](deployment.md).

## See also

- [Configuration](configuration.md)
- [Filters](filters.md)
- [Client](client.md)
- [Operations](operations.md)
- [Deployment](deployment.md)
