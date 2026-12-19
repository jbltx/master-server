# Protocol

This page describes the wire format of Valve's legacy Master Server Query Protocol as this project implements it. It is for people writing a game server, a client or another master that must talk to this one, and for anyone changing the `valve` package.

Valve's public description of the protocol is the [Master Server Query Protocol](https://developer.valvesoftware.com/wiki/Master_Server_Query_Protocol) page on the Valve Developer Community wiki. This page describes only what the code in [`valve`](../valve) does.

## Overview

- Transport: UDP over IPv4. The server listens on a `udp4` socket and drops datagrams from senders that are not IPv4.
- Game servers send challenge requests, registrations and quit packets to the master.
- Clients send list requests to the master.
- The master sends challenge replies and list replies. It never acknowledges a registration or a quit.
- Packets sent to the master start with one header byte. Packets sent by the master start with `FF FF FF FF`, then a type byte, then `0A`.
- The server reads at most 2048 bytes of each datagram (`readBufferSize` in [`server/server.go`](../server/server.go)).

| Packet | Direction | First bytes | Encode | Decode |
| --- | --- | --- | --- | --- |
| List request | client to master | `31` | `ListRequest.Marshal` | `ParseListRequest` |
| List reply | master to client | `FF FF FF FF 66 0A` | `MarshalListResponse` | `ParseListResponse` |
| Challenge request | game server to master | `71` | `MarshalChallengeRequest`, `ChallengeRequest.Marshal` | `ParseChallengeRequest` |
| Challenge reply | master to game server | `FF FF FF FF 73 0A` | `MarshalChallengeResponse`, `MarshalChallengeResponseEcho` | `ParseChallengeResponse`, `ParseChallengeResponseEcho` |
| Registration | game server to master | `30 0A` | `ServerInfo.MarshalRegistration` | `ParseRegistration` |
| Quit | game server to master | `62 0A` | `MarshalQuit` | `IsQuit` |

The header bytes are constants in [`valve/valve.go`](../valve/valve.go): `RequestServerListHeader` (`0x31`), `RequestJoinHeader` (`0x71`), `RequestChallengeHeader` (`0x30`) and `RequestQuitHeader` (`0x62`). The server dispatches on the first byte alone. A datagram that is empty, or starts with any other byte, is dropped and counted as malformed.

All numbers in challenge packets are little-endian. Ports in list replies are big-endian. The parsers treat the text in list requests and registrations as bytes and do not check its encoding.

## List request

A client asks for one page of servers.

| Offset | Size | Field | Encoding |
| --- | --- | --- | --- |
| 0 | 1 | Header | `31` |
| 1 | 1 | Region | one byte, see [Regions](#regions) |
| 2 | variable | Seed | `ip:port` as text, then `00` |
| after the seed | variable | Filter | backslash key/value text, then `00` |

Rules enforced by `ParseListRequest`:

- The packet must be at least 2 bytes and start with `31`.
- The seed ends at the first `00`. An empty seed means `0.0.0.0:0`.
- A seed that is not an IPv4 `ip:port` is an error. Host names and IPv6 are rejected.
- The filter ends at the next `00`. A missing filter or missing final `00` is accepted.
- The filter is not checked here. It is parsed by `ParseFilter`, which never fails. See [filters](filters.md).

The first request of a listing, every region, filter `\gamedir\cstrike` (from `ExampleListRequest_Marshal` in [`valve/example_test.go`](../valve/example_test.go)):

```text
31                                  header
FF                                  region: all
30 2E 30 2E 30 2E 30 3A 30 00       seed "0.0.0.0:0" and its terminator
5C 67 61 6D 65 64 69 72 5C 63 73    filter "\gamedir\cstrike"
74 72 69 6B 65 00                   ... and its terminator
```

A next-page request, region Europe, no filter, seed `1.2.3.4:27015` (from `ExampleListRequest_Marshal_nextPage`):

```text
31                                         header
03                                         region: Europe
31 2E 32 2E 33 2E 34 3A 32 37 30 31 35 00  seed "1.2.3.4:27015"
00                                         empty filter
```

Source: no golden test covers the list request. Its layout is checked by `TestListRequest` in [`valve/valve_test.go`](../valve/valve_test.go) and by the fuzz target `FuzzParseListRequest`.

## List reply

The master answers a list request with one page of addresses.

| Offset | Size | Field | Encoding |
| --- | --- | --- | --- |
| 0 | 6 | Header | `FF FF FF FF 66 0A` |
| 6 | 6 per entry | Address | 4 bytes IPv4, then the port as 2 bytes big-endian |
| last | 6 | End of list | `00 00 00 00 00 00` (`0.0.0.0:0`), on the last page only |

Rules enforced by `ParseListResponse`:

- The packet must start with the 6-byte header.
- The body must be a multiple of 6 bytes.
- An entry of `0.0.0.0:0` ends the list. It is not returned, and anything after it is ignored. `final` is true.
- A body with no `0.0.0.0:0` entry is a page that is not the last one. `final` is false.

Two servers and the end marker (from `ExampleParseListResponse`):

```text
FF FF FF FF 66 0A     header
01 02 03 04 69 87     1.2.3.4:27015  (0x6987 = 27015)
05 06 07 08 69 88     5.6.7.8:27016
00 00 00 00 00 00     end of list
```

Source: no golden test covers the list reply. Its layout is checked by `TestListResponse` in [`valve/valve_test.go`](../valve/valve_test.go) and by the fuzz target `FuzzParseListResponse`.

## Challenge request

A game server asks for a challenge number before it registers. Three forms are accepted. `ParseChallengeRequest` requires only that the first byte is `71`.

| Form | Bytes | Meaning |
| --- | --- | --- |
| Plain | `71` | No echo number. |
| Old Xash | `71 FF` | No echo number. |
| Xash3D FWGS | `71 FF` then 4 bytes | Echo number, little-endian, in bytes 2 to 5. |

| Offset | Size | Field | Encoding |
| --- | --- | --- | --- |
| 0 | 1 | Header | `71` |
| 1 | 1 | Marker | `FF` (Xash forms only) |
| 2 | 4 | Echo number | uint32, little-endian (Xash3D FWGS form only) |

Rules:

- A packet of at least 6 bytes whose second byte is `FF` carries an echo number in bytes 2 to 5. Bytes after the sixth are ignored.
- Any other packet starting with `71` is a plain request. This includes `71 FF` alone.

Examples (from `ExampleMarshalChallengeRequest`):

```text
71                    plain request
71 FF 21 43 65 87     Xash3D FWGS request, echo number 0x87654321
```

Sources:

- Plain form: anzz1/hlmaster (`hlmaster.c`) and wtrsltnk/hlmaster (`src/HLMaster.cpp`) dispatch on the first byte alone (`TestGoldenChallengeRequestValve`).
- `71 FF` alone: FWGS/xash3d-master, `crates/xash3d-protocol/src/net/server.rs`, test `challenge_old` (`TestGoldenChallengeRequestXashOld`).
- `71 FF` and a number: FWGS/xash3d-fwgs, `engine/common/protocol.h` and `engine/common/masterlist.c`; FWGS/pymaster, `pymaster.py`; FWGS/xash3d-master, `crates/xash3d-protocol/src/net/master.rs` (`TestGoldenChallengeXashEcho`).

## Challenge reply

The master answers a challenge request with a challenge number. The reply has a 4-byte body, or an 8-byte body when the request carried an echo number.

| Offset | Size | Field | Encoding |
| --- | --- | --- | --- |
| 0 | 6 | Header | `FF FF FF FF 73 0A` |
| 6 | 4 | Challenge | int32, little-endian |
| 10 | 4 | Echo number | uint32, little-endian (14-byte form only) |

Rules enforced by `ParseChallengeResponseEcho`:

- The packet must start with the 6-byte header.
- The body must be exactly 4 or 8 bytes. Anything else is an error.

The server picks a random challenge from 1 to 2^31 - 1 (`newChallenge` in [`server/server.go`](../server/server.go)). A number in that range reads the same whether a game server prints it signed or unsigned.

10-byte reply, challenge `0x12345678` (from `ExampleMarshalChallengeResponse`):

```text
FF FF FF FF 73 0A     header
78 56 34 12           challenge 0x12345678, little-endian
```

14-byte reply to the Xash3D FWGS request above (from `ExampleMarshalChallengeResponseEcho`):

```text
FF FF FF FF 73 0A     header
78 56 34 12           challenge 0x12345678
21 43 65 87           echo number 0x87654321, copied from the request
```

Sources:

- Little-endian challenge: FWGS/xash3d-master, `crates/xash3d-protocol/src/net/master.rs`, test `challenge_response_old`; FWGS/pymaster, `pymaster.py` (`TestGoldenChallengeResponseLittleEndian`).
- 14-byte form: FWGS/xash3d-fwgs, `engine/server/sv_main.c` reads the challenge then the echo number; FWGS/pymaster, `pymaster.py`; FWGS/xash3d-master, `crates/xash3d-protocol/src/net/master.rs` (`TestGoldenChallengeXashEcho`).

## Registration

A game server sends its details with the challenge it received.

| Offset | Size | Field | Encoding |
| --- | --- | --- | --- |
| 0 | 2 | Header | `30 0A` |
| 2 | variable | Pairs | `\key\value\key\value...` as text |
| end | 0 or more | Trailer | `0A` and `00` bytes, ignored |

Rules enforced by `ParseRegistration`:

- The packet must start with `30 0A`.
- Trailing `0A` and `00` bytes are removed before parsing.
- The text is split on `\`. A leading `\` is skipped. A trailing key without a value gets an empty value.
- Only the `challenge` key is required. A packet without it is an error.
- `challenge` accepts a signed or an unsigned 32-bit decimal (from -2147483648 to 4294967295). A value above 2147483647 is stored as the same 32 bits in an `int32`.
- `protocol`, `players`, `max`, `bots` and `appid` must be signed 32-bit decimals. `region` must be 0 to 255. Any other value is an error.
- Booleans (`password`, `lan`, `secure`) are true only for `1`.
- `os` is stored in lower case.
- Missing keys keep their zero value, except `region`, which defaults to `255` (all).
- Unknown keys, such as `nat`, are ignored.
- When a key appears twice, the last value wins.

`MarshalRegistration` writes every standard key in a fixed order, then `appid`, `gametype`, `gamedata` and `name` when they are not zero, then `0A`. Values must not contain `\`. Example (from `ExampleServerInfo_MarshalRegistration`):

```text
"0\n\\protocol\\48\\challenge\\12345\\players\\0\\max\\16\\bots\\0\\gamedir\\valve\\map\\crossfire\\password\\0\\os\\l\\lan\\0\\region\\3\\type\\d\\secure\\0\\version\\1.0\\product\\valve\n"
```

A Xash3D registration taken from FWGS/xash3d-master, `crates/xash3d-protocol/src/net/server.rs`, test `server_add_bots_is_a_number` (`TestGoldenRegistrationXash`). It has protocol 48, an unsigned challenge above 2147483647, a `nat` key and no trailing newline:

```text
0\n
\protocol\48\challenge\4161802725\players\0\max\32\bots\3\gamedir\valve
\map\rats_bathroom\type\d\password\0\os\l\secure\0\lan\0\version\0.19.4
\region\255\product\valve\nat\0
```

It is shown on three lines here; on the wire it is one run of text after `30 0A`. The challenge decodes to the `int32` value -133164571, which has the same bits as 4161802725.

Sources:

- Trailing newline optional: FWGS/xash3d-master, `crates/xash3d-protocol/src/net/server.rs`, test `server_add_ends_with_nl` (`TestGoldenRegistrationTrailingNewline`).
- Protocol number not validated: anzz1/hlmaster, `hlmaster.c` checks for 47 or 48; FWGS/xash3d-fwgs, `engine/common/protocol.h` uses 49 (`TestGoldenRegistrationProtocols`). This project accepts any value.
- Unsigned challenge: FWGS/xash3d-fwgs, `engine/server/sv_main.c` prints it with `%u`. The signed form of the same bits is accepted without a source (`TestGoldenRegistrationSignedChallenge`).

### Registration keys

| Key | Field | Type | Source |
| --- | --- | --- | --- |
| `protocol` | `Protocol` | int32 | Sent in the FWGS/xash3d-master test data |
| `challenge` | `Challenge` | int32 or uint32, required | Sent in the FWGS/xash3d-master test data |
| `players` | `Players` | int32 | Sent in the FWGS/xash3d-master test data |
| `max` | `Max` | int32 | Sent in the FWGS/xash3d-master test data |
| `bots` | `Bots` | int32 | Sent in the FWGS/xash3d-master test data |
| `gamedir` | `GameDir` | text | Sent in the FWGS/xash3d-master test data |
| `map` | `Map` | text | Sent in the FWGS/xash3d-master test data |
| `password` | `Password` | boolean | Sent in the FWGS/xash3d-master test data |
| `os` | `OS` | text, lower-cased | Sent in the FWGS/xash3d-master test data |
| `lan` | `Lan` | boolean | Sent in the FWGS/xash3d-master test data |
| `region` | `Region` | 0 to 255 | Sent in the FWGS/xash3d-master test data |
| `type` | `Type` | text | Sent in the FWGS/xash3d-master test data |
| `secure` | `Secure` | boolean | Sent in the FWGS/xash3d-master test data |
| `version` | `Version` | text | Sent in the FWGS/xash3d-master test data |
| `product` | `Product` | text | Sent in the FWGS/xash3d-master test data |
| `appid` | `AppID` | int32 | None of the cited projects sends it. Accepted so the `appid` and `napp` filters can work. |
| `gametype` | `Tags` | comma-separated text | Accepted without a source, to feed the `gametype` filter that serverstf/python-valve documents. |
| `gamedata` | `GameData` | comma-separated text | None of the cited projects sends it. Accepted so the `gamedata` and `gamedataor` filters can work. |
| `name` | `Name` | text | None of the cited projects sends it. Accepted so the `name_match` filter can work. |

"Sent in the FWGS/xash3d-master test data" means the key appears in the registrations of `TestGoldenRegistrationXash` and `TestGoldenRegistrationTrailingNewline`.

## Quit

A game server tells the master it is shutting down.

| Offset | Size | Field | Encoding |
| --- | --- | --- | --- |
| 0 | 2 | Quit | `62 0A` |
| 2 | 0 or 1 | Terminator | `00`, optional |

`IsQuit` accepts exactly `62 0A` or `62 0A 00`. Any other packet starting with `62` is dropped as malformed. `MarshalQuit` writes `62 0A` (from `ExampleMarshalQuit`).

Sources: FWGS/xash3d-fwgs, `engine/common/protocol.h` and `engine/common/masterlist.c`, send the 2 bytes; FWGS/pymaster, `protocol.py`, matches the same prefix (`TestGoldenQuit`). The 3-byte form is accepted without a source, for engines that send the C string with its terminator.

## The registration exchange

```mermaid
sequenceDiagram
    participant G as Game server
    participant M as Master
    G->>M: Challenge request 71
    M->>G: Challenge reply 73 with challenge
    G->>M: Registration 30 0A with challenge
    Note over M: No acknowledgement
    G->>M: Quit 62 0A
    Note over M: Server removed, no reply
```

- The master records the challenge it sends for the sender's address and port (`PutChallenge`). A new challenge request replaces the previous one.
- A challenge is valid for the challenge expiration given to the store (`store.Options.ChallengeExpiration`; the command's default is 30 seconds). See [configuration](configuration.md).
- A challenge registers at most once. The master takes it from the store when a registration arrives from that sender (`TakeChallenge`). A matching registration uses it up.
- When a challenge is pending but the registration carries another number, the master puts the same challenge back (`PutChallenge`) and sends it again. Putting it back restarts its expiry time. So a registration with a forged source address and a wrong number does not throw away the challenge the real sender is about to answer. The `challenges` counter does not count this reply, since no new challenge was issued; `bad_challenges` does. When the store fails to put it back, the master counts a store error, logs it and sends no reply.
- The registration must come from the same address and port that received the challenge, and carry the same number. The master compares only the challenge; it does not check other keys.
- When the challenge is missing, expired or wrong, the master counts a bad challenge, does not register the server, and sends a challenge reply to the sender: the pending challenge when one is pending, otherwise a new one. The reply is the 14-byte form, carrying the sender's echo number, when that sender (same address and port) sent its latest challenge request in the Xash3D FWGS form less than 1 minute before. Otherwise it is the 10-byte form. The master forgets the number when that sender sends a plain or old Xash challenge request, registers successfully, or sends a quit. It keeps the number in the server process, not in the store, so a master process that did not see the challenge request answers with the 10-byte form. See [architecture](architecture.md#the-echo-table) for the limits.
- When the challenge is right, the master stores the server's details and its heartbeat time (`UpsertServer`). A registration from an address and port already listed is a refresh: it replaces the details and the time.
- To stay listed, a game server repeats the whole exchange before the heartbeat expiration (`store.Options.HeartbeatExpiration`; the command's default is 600 seconds). A server not refreshed for that long is no longer listed.
- A quit from the same address and port removes the server at once. A quit from an address that is not listed does nothing.

## Listing and paging

- The first request uses the seed `0.0.0.0:0`.
- The master returns servers whose address sorts after the seed, in ascending order of IPv4 address, then port. The order is the order of `Endpoint.Key`, which is `ip<<16 | port`.
- Each reply holds at most the page size. The master asks the store for one more server than the page size to know whether more remain.
- When no more remain, the reply ends with `0.0.0.0:0`. Otherwise the reply has no end marker, and the client sends the same request again with the last address it received as the seed.
- The `client` package stops with an error if a page that is not the last one is empty, or does not move past the seed, or after 10000 pages (`client.MaxPages`).
- The region byte selects servers that registered with that region. Region `FF` (all) selects every server. A server that registered without a `region` key has region `FF` and is selected only by requests for all regions.
- The filter is described in [filters](filters.md).

The page size is 231 by default and at most 231 (`server.MaxPageSize`). A full last page is:

```text
6 (header) + 231 * 6 (addresses) + 6 (end marker) = 1398 bytes
```

which stays within 1400 bytes. 232 addresses would make 1404 bytes. `ExampleMarshalListResponse` prints 1398 for a final page of 231 and 1392 for the same page without the end marker.

## Regions

From [`valve/valve.go`](../valve/valve.go).

| Code | Constant | Region |
| --- | --- | --- |
| `0x00` | `RegionUSEastCoast` | United States, east coast |
| `0x01` | `RegionUSWestCoast` | United States, west coast |
| `0x02` | `RegionSouthAmerica` | South America |
| `0x03` | `RegionEurope` | Europe |
| `0x04` | `RegionAsia` | Asia |
| `0x05` | `RegionAustralia` | Australia |
| `0x06` | `RegionMiddleEast` | Middle East |
| `0x07` | `RegionAfrica` | Africa |
| `0xFF` | `RegionAll` | Every region |

Other values from 0 to 255 are accepted in both list requests and registrations, and match only themselves.

## Operating system codes

From [`valve/valve.go`](../valve/valve.go). The `os` key is lower-cased when parsed.

| Code | Constant | Platform |
| --- | --- | --- |
| `w` | `Windows` | Windows |
| `l` | `Linux` | Linux |
| `o` | `OSX` | macOS |

## What was verified

The golden tests in [`valve/golden_test.go`](../valve/golden_test.go) hold fixed bytes taken from open-source implementations. No Valve game server binary was run to check this project.

Checked against open-source implementations:

- Challenge numbers are little-endian: FWGS/xash3d-master, FWGS/pymaster.
- The plain challenge request is the single byte `71`: anzz1/hlmaster, wtrsltnk/hlmaster.
- Old Xash engines send `71 FF`: FWGS/xash3d-master.
- Xash3D FWGS sends `71 FF` and a number, and expects a 14-byte reply that echoes it: FWGS/xash3d-fwgs, FWGS/pymaster, FWGS/xash3d-master.
- A Xash3D registration with protocol 48, an unsigned challenge and a `nat` key parses: FWGS/xash3d-master.
- A registration parses with or without a trailing newline: FWGS/xash3d-master.
- anzz1/hlmaster accepts protocol 47 or 48, and Xash3D FWGS sends 49: anzz1/hlmaster, FWGS/xash3d-fwgs.
- Xash3D FWGS prints the challenge unsigned: FWGS/xash3d-fwgs.
- The quit packet is `62 0A`: FWGS/xash3d-fwgs, FWGS/pymaster.
- The `gametype` filter matches servers that hold all the given tags: serverstf/python-valve.

Accepted without a source:

- A challenge written as a signed decimal.
- Any protocol number, not only the ones above.
- The quit packet with a trailing `00`.
- The registration keys `appid`, `gametype`, `gamedata` and `name`.
- The layouts of the list request and the list reply, which no golden test covers.
- The echo number in the challenge reply sent after a bad challenge. It was not tested against a Xash3D FWGS game server.

## See also

- [Filters](filters.md)
- [Client](client.md)
- [Architecture](architecture.md)
- [Library](library.md)
- [`valve/golden_test.go`](../valve/golden_test.go)
