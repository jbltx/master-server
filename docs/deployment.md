# Deployment

This page shows how to run master-server as a long-lived service: on a Linux host under systemd, or in a container. It also covers the network, storage and upgrades.

## Before you start

The process needs:

- one inbound UDP port, 27010 by default, for game servers and clients;
- optionally one TCP port for the read-only status page, off by default;
- optionally a MongoDB database, if you want state to survive restarts.

The server is IPv4 only. It listens on an IPv4 address and ignores datagrams from other address families.

With the default ports it needs no privileges. Run it as an unprivileged user.

## Network

The UDP port must be reachable from every game server that registers and every client that asks for a list.

The server records the source address and port of each registration packet as the game server's address, and hands that address out in list replies. It also applies the per-address rate limit to the source address. So anything between the internet and the process that rewrites source addresses breaks the server:

- NAT in front of the process (source NAT, masquerading);
- a UDP load balancer or proxy that does not keep the client address;
- a container network that forwards packets through a userland proxy.

When that happens, lists hand out the address of the middle box instead of the game servers, and the rate limit treats every sender as one address. Make sure the process sees the real source address of each packet. This is the most important thing to get right.

Open the UDP port in the host firewall. With `ufw`:

```sh
sudo ufw allow 27010/udp
```

With `nftables`, in an existing `inet filter` table with an `input` chain:

```sh
sudo nft add rule inet filter input udp dport 27010 accept
```

The status page has no authentication. Keep `dashboard.host` on `127.0.0.1`, or put the page behind something that authenticates. The server logs a warning when the page listens on a non-loopback address.

## Install the binary

From a [release](https://github.com/jbltx/master-server/releases): each archive is named `master-server_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows), where `<version>` is the tag without its `v`. The `master-server-nomongo_...` archives hold a binary built without the MongoDB driver. Check the archive against `checksums.txt`, then install the binary:

```sh
version=0.1.3
curl -LO "https://github.com/jbltx/master-server/releases/download/v${version}/master-server_${version}_linux_amd64.tar.gz"
curl -LO "https://github.com/jbltx/master-server/releases/download/v${version}/checksums.txt"
sha256sum -c checksums.txt --ignore-missing
tar -xzf "master-server_${version}_linux_amd64.tar.gz" master-server
sudo install -m 0755 master-server /usr/local/bin/master-server
master-server --version
```

With Go installed (the version in `go.mod`):

```sh
go install github.com/jbltx/master-server@latest
sudo install -m 0755 "$(go env GOPATH)/bin/master-server" /usr/local/bin/master-server
```

Add `-tags nomongo` to `go install` to leave the MongoDB driver out.

## Configuration file

Start from [`examples/config.yaml`](../examples/config.yaml). It lists every key at its default value, with what it does and the environment variable that overrides it.

```sh
sudo install -d -m 0755 /etc/master-server
sudo install -m 0644 examples/config.yaml /etc/master-server/config.yaml
```

The keys people usually change:

- `host` and `port`: the UDP listen address and port.
- `database.*`: the storage driver, and the MongoDB connection string and database name.
- `dashboard.*`: the status page port and address.

The connection string in `database.url` can hold credentials. A file that holds them should be readable only by the user that runs the server (mode `0600` or `0640`). The systemd setup below keeps credentials out of the file instead.

Every key can also come from an environment variable: prefix `MASTERSERVER_`, upper case, dots replaced by underscores, for example `MASTERSERVER_DATABASE_URL`. The environment overrides the file. See [configuration.md](configuration.md).

With `-c`, the server reads only that file, and fails if it does not exist. Without `-c`, it looks in `~/.master-server/config.yaml` and next to the executable, and writes a default file under the home directory if it finds none. For a service, always pass `-c`.

## Run under systemd

The example unit, [`examples/master-server.service`](../examples/master-server.service), runs `/usr/local/bin/master-server -c /etc/master-server/config.yaml` as a transient unprivileged user (`DynamicUser=yes`), with no capabilities and a read-only view of the system. It restarts the process when it fails.

The dynamic user is not root, so it must be able to read the config file. The simplest correct setup is a world-readable file with no secrets in it, and secrets in an environment file. systemd reads the environment file as root before it starts the process, so that file can stay `0600 root:root`.

1. Install the binary as above.
2. Install the config file, mode `0644`:

   ```sh
   sudo install -d -m 0755 /etc/master-server
   sudo install -m 0644 examples/config.yaml /etc/master-server/config.yaml
   ```

3. If you use MongoDB, set the driver, the database name and the connection string. Put the connection string, which can hold credentials, in the environment file, not in `config.yaml`:

   ```sh
   sudo install -m 0600 /dev/null /etc/master-server/environment
   sudoedit /etc/master-server/environment
   ```

   ```sh
   MASTERSERVER_DATABASE_DRIVER=mongo
   MASTERSERVER_DATABASE_NAME=masterserver
   MASTERSERVER_DATABASE_URL=mongodb://master:secret@db.example.internal:27017/?tls=true
   ```

   The driver must be set: `config.yaml` copied from the example says `driver: memory`, and a URL does not override that; the server would print `warning: database.url is set but database.driver is memory, so the URL is ignored; set database.driver to mongo to use MongoDB` and use `memory`. You can set `driver` and `name` in `config.yaml` instead. The unit reads this file if it exists (`EnvironmentFile=-/etc/master-server/environment`).

4. Install the unit, then enable and start it:

   ```sh
   sudo install -m 0644 examples/master-server.service /etc/systemd/system/master-server.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now master-server
   ```

5. Read the logs. The process logs to stderr, which the journal collects:

   ```sh
   systemctl status master-server
   journalctl -u master-server -f
   ```

   A good start logs `master server listening` with the address. Start-up warnings, such as an unknown key in the file, an unknown `MASTERSERVER_*` variable or a URL the memory driver ignores, appear in the journal as plain `warning: ...` lines. See [Operations](operations.md#logs).

6. After a change to the config or environment file, restart the service. The process reads its configuration once at start and does not reload it:

   ```sh
   sudo systemctl restart master-server
   ```

7. Stop it:

   ```sh
   sudo systemctl stop master-server
   ```

If you set `port` or `dashboard.port` below 1024, the unit's empty `CapabilityBoundingSet=` stops the process from binding it. Use a port above 1024.

## Run in a container

No image is published to a registry. Build it yourself from the [`Dockerfile`](../Dockerfile) at the repository root:

```sh
docker build --build-arg VERSION=0.1.3 -t master-server:0.1.3 .
docker build --build-arg VERSION=0.1.3 --build-arg TAGS=nomongo -t master-server:0.1.3-nomongo .
```

`VERSION` is what `--version` and the status page show: the image prints `master-server version <VERSION>`, or `master-server version dev` without the argument. `TAGS=nomongo` leaves the MongoDB driver out. The image is based on `gcr.io/distroless/static-debian12:nonroot`: it runs as a non-root user and carries CA certificates for MongoDB over TLS.

Configured by environment variables, with no file:

```sh
docker run -d --name master-server --network host \
  -e MASTERSERVER_DATABASE_DRIVER=mongo \
  -e MASTERSERVER_DATABASE_URL='mongodb://master:secret@db.example.internal:27017/?tls=true' \
  -e MASTERSERVER_DATABASE_NAME=masterserver \
  master-server:0.1.3
```

Set `MASTERSERVER_DATABASE_DRIVER=mongo` explicitly. Without `-c`, the process writes a default config file under its home directory in the container on first start. That file leaves the driver empty, so a URL alone selects MongoDB, but a file kept from 0.1.0 or 0.1.1, or one saved by `setup` with the memory driver, says `driver: memory`, and then the URL is ignored with a warning. Setting the driver explicitly does not depend on which file is there.

With `--read-only`, the process cannot write that file. It prints `warning: could not write the default config file: ... read-only file system` and runs on the defaults and the environment.

With a mounted config file:

```sh
docker run -d --name master-server --network host \
  -v /etc/master-server/config.yaml:/etc/master-server/config.yaml:ro \
  master-server:0.1.3 -c /etc/master-server/config.yaml
```

The process runs as uid 65532, so the mounted file must be readable by that uid.

### Container networking

On Linux, use host networking (`--network host`), so that packets do not go through the runtime's port forwarding and the process can see their real source address, as described in [Network](#network). This setup has not been tested yet.

If you publish the port instead (`-p 27010:27010/udp`), packets go through the container runtime's port forwarding. Depending on the runtime and its settings, that path may rewrite the source address, for example when a userland proxy forwards the packets. For example, on Docker Desktop for macOS with `-p 127.0.0.1:27994:27010/udp`, a registration sent from the host from `127.0.0.1:51022` was recorded as `172.17.0.1:64852`: both the address and the port were rewritten. Check what the server sees before you rely on it: register a game server from another machine and compare the address in a list reply, or on the status page, with the real one.

To reach the status page from the host:

- with host networking, the default `dashboard.host` of `127.0.0.1` works as on a normal host;
- with a published port, `127.0.0.1` inside the container is not reachable through the published port, so set `dashboard.host` to `0.0.0.0` and publish the page only on the host's loopback:

  ```sh
  docker run -d --name master-server \
    -p 27010:27010/udp \
    -p 127.0.0.1:8080:8080/tcp \
    -e MASTERSERVER_DASHBOARD_PORT=8080 \
    -e MASTERSERVER_DASHBOARD_HOST=0.0.0.0 \
    master-server:0.1.3
  ```

  The page then listens on every IPv4 interface in the container (the log shows `status page listening addr=0.0.0.0:8080`), and the server logs a warning that it is reachable from other machines; here only the host's loopback can reach it, at `http://127.0.0.1:8080/api/status`.

`docker stop` sends SIGTERM; the process exits with status 0, well within the default stop timeout. `docker restart` works too.

## Storage

### Memory

The `memory` driver is the default. It keeps registered servers and pending challenges in the process. Everything is lost when the process stops.

After a restart the list is empty, and no challenge is pending. A registration that arrives without a pending challenge is not accepted: the server replies with a new challenge. A game server is listed again once it completes the challenge and registration exchange. Until then, clients do not see it.

### MongoDB

The `mongo` driver keeps state in MongoDB, so a restart does not empty the list. Set:

- `database.driver` to `mongo`, explicitly. An empty driver with a URL selects `mongo`, but the example file and files written on first start by 0.1.0 and 0.1.1 say `memory`, and a URL does not override that (the server prints a warning and uses `memory`);
- `database.url` to the [connection string](https://www.mongodb.com/docs/manual/reference/connection-string/);
- `database.name` to the database name.

At start, the server connects, pings the database, and fails if it cannot. It uses two collections, `game-servers` and `challenges`, and creates a TTL index on each so that MongoDB removes expired entries: one for `heartbeatexpiration` and one for `challengeexpiration`. When the expiration in the config changes, the server updates the existing index. The database user needs rights to read and write those collections and to create and modify their indexes.

For TLS, add `tls=true` to the connection string; the driver checks the server certificate against the system CA certificates. The container image carries them.

Keep the connection string out of files others can read: in an environment variable, in the systemd environment file, or in a `0600` config file.

A binary built with `-tags nomongo` refuses to start with the `mongo` driver and says so.

## Stopping and upgrading

The server stops on SIGINT or SIGTERM. It closes the UDP socket and the status page, then closes the store, and exits with status 0. On any error, such as a port already in use, an invalid config when not in a terminal, or a database it cannot reach at start, it prints `error: <reason>` to stderr and exits with status 1.

To upgrade, replace the binary and restart:

```sh
sudo install -m 0755 master-server /usr/local/bin/master-server
sudo systemctl restart master-server
```

For a container, build the new image and recreate the container.

Read [CHANGELOG.md](../CHANGELOG.md) before you upgrade, for changes to config keys. [configuration.md](configuration.md) describes the keys of the current version. A key the server no longer uses is ignored; the old `domain` key also logs a warning.

With the memory driver, a restart empties the list until game servers register again (see [Storage](#storage)).

## Checklist

Before you expose the UDP port to the internet:

- The process sees the real source address of each packet: no NAT, UDP proxy or userland port forwarding in front of it.
- The firewall allows the UDP port, and only that port.
- The status page is off, on loopback, or behind something that authenticates.
- The rate limits (`ratelimit.*`) are on. They protect third parties from UDP amplification.
- Database credentials are not in a world-readable file.
- The process runs as an unprivileged user.
- `master-server --version` prints the version you expect.
- A test registration from another machine shows up with its real address.

## See also

- [Documentation index](README.md)
- [Getting started](getting-started.md)
- [Configuration](configuration.md)
- [Operations](operations.md)
- [Architecture](architecture.md)
- [`examples/config.yaml`](../examples/config.yaml)
- [`examples/master-server.service`](../examples/master-server.service)
- [`Dockerfile`](../Dockerfile)
- [CHANGELOG.md](../CHANGELOG.md)
