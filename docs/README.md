# Master server manual

This is the manual of `master-server`, a UDP master server and client for Valve's legacy Master Server Query Protocol. The user manual covers running it; the technical manual covers how it works and how to build on it.

Where to start:

- To run a server, read [Getting started](getting-started.md).
- To write code against the Go packages, read [Library](library.md).
- To learn what goes over the wire, read [Protocol](protocol.md).

## User manual

| Page | Answers |
| --- | --- |
| [Getting started](getting-started.md) | How do I install it, start it, register a server and list it? |
| [Configuration](configuration.md) | Which settings exist, where do they come from, and what do the errors mean? |
| [Filters](filters.md) | How do I write a list filter, and what does each key match? |
| [Client](client.md) | How do I use the `client` subcommand, by hand or in scripts? |
| [Operations](operations.md) | What do the status page, counters and logs tell me, how do the rate limits work, and how do I fix common problems? |
| [Deployment](deployment.md) | How do I run it as a service or in a container? |

## Technical manual

| Page | Answers |
| --- | --- |
| [Protocol](protocol.md) | What bytes are exchanged, and what was checked against other implementations? |
| [Architecture](architecture.md) | How are the packages organised, and how does a packet flow through the server? |
| [Library](library.md) | How do I use the Go packages in my own program? |
| [Development](development.md) | How do I build, test and release it? |

The [changelog](../CHANGELOG.md) lists the changes in each release.
