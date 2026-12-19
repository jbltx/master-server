# Filters

This page describes the filter a client sends with a list request: how it is written, every key the server supports, and how the server matches it. It ends with worked examples run against a real server.

## How a filter is written

A filter is a list of `\key\value` pairs written one after the other:

```text
\gamedir\cstrike\map\de_dust2\secure\1
```

- Every condition must hold for a server to be listed. There is no "or" at the top level; use [`nor`](#nor-and-nand) for that.
- Keys are case-sensitive and written in lower case; `\GAMEDIR\cstrike` is an unknown key. Values are matched without regard to case, so `\gamedir\CSTRIKE` matches `cstrike`.
- An empty filter lists every server.

With the [client](client.md), write the filter after `LIST`:

```text
>> LIST \gamedir\cstrike\map\de_dust2
```

### Region

A list request also carries a region byte, separate from the filter. A request for region `255` (all regions) matches every server. A request for any other region only matches servers that registered with that region.

A game server that sends no `region` key is stored with region `255`, so it only appears in requests for all regions. The `client` command always asks for all regions.

| Code | Region |
| --- | --- |
| 0 | US east coast |
| 1 | US west coast |
| 2 | South America |
| 3 | Europe |
| 4 | Asia |
| 5 | Australia |
| 6 | Middle East |
| 7 | Africa |
| 255 | All regions |

## Keys

The server compares each key with the data the game server sent in its last registration.

| Key | Matches servers that |
| --- | --- |
| `\dedicated\1` | have type `d` (dedicated) |
| `\proxy\1` | have type `p` (spectator proxy) |
| `\secure\1` | sent `secure` `1` |
| `\linux\1` | sent `os` `l` |
| `\password\0` | have no password |
| `\password\1` | have a password |
| `\empty\1` | are **not** empty: at least one player |
| `\full\1` | are **not** full: fewer players than `max` |
| `\noplayers\1` | have no players |
| `\white\1` | nothing; there is no whitelist |
| `\gamedir\<dir>` | run that game directory |
| `\map\<map>` | run that map |
| `\appid\<n>` | sent that app id; never matches a server that sent no app id |
| `\napp\<n>` or `\nappid\<n>` | did not send that app id, including servers that sent none |
| `\gametype\<a,b,...>` | have every listed tag in their `gametype` key |
| `\gamedata\<a,b,...>` | have every listed value in their `gamedata` key |
| `\gamedataor\<a,b,...>` | have at least one listed value in their `gamedata` key |
| `\name_match\<pattern>` | have a name matching the pattern |
| `\version_match\<pattern>` | have a version matching the pattern |
| `\gameaddr\<ip>` | are at that IPv4 address, any port |
| `\gameaddr\<ip:port>` | are at that address and port |
| `\nor\<n>` | match none of the next `n` pairs; see [nor and nand](#nor-and-nand) |
| `\nand\<n>` | do not match all of the next `n` pairs |
| `\collapse_addr_hash\1` | one server per IP address; see [collapse_addr_hash](#collapse_addr_hash) |

Details:

- Tag lists are split on commas. Spaces around each tag are removed and empty tags are skipped.
- In a pattern, `*` matches any run of characters, including none. Every other character is literal. The whole name must match: `dust*` matches `Dust2 Only EU`, but `dust` does not.

### Traps

- `\empty\1` means "not empty" and `\full\1` means "not full". This follows the protocol, not the English words.
- `\white\1` matches nothing, because the server has no whitelist.
- A flag key (`dedicated`, `proxy`, `secure`, `linux`, `empty`, `full`, `noplayers`, `white`) with any value other than `1` adds no condition. `\dedicated\0` does not mean "not dedicated"; it is ignored.
- `password` with a value other than `0` or `1` adds no condition.
- An unknown key is skipped with its value.
- A condition with an invalid value matches nothing. For example `\appid\abc`, or `\gameaddr\` with something that is not an IPv4 address.
- A condition on data a server never sent is false. A server that sent no `name` never matches `name_match`, even `\name_match\*`. The same holds for `version_match`, `gametype` and `gamedata`.
- `\appid\0` matches nothing, because app id 0 means "not sent".

The registration keys `appid`, `gamedata` and `name` are accepted so that these filters can work, but none of the open-source projects this server was checked against sends them. See [Protocol](protocol.md).

## nor and nand

`\nor\N` and `\nand\N` take the next `N` pairs as a group:

- `nor` holds when none of the group's conditions hold.
- `nand` holds when not all of the group's conditions hold. An empty `nand` group holds.

`N` counts pairs, not conditions. Unknown keys inside the group still count. A nested `nor` or `nand` counts as one pair, and the pairs of its own group count too. So in:

```text
\nor\4\nand\2\gamedir\cstrike\secure\1\proxy\1
```

the `nor` group is the four pairs `nand`, `gamedir`, `secure` and `proxy`. The `nand` takes `gamedir` and `secure`. The filter reads: not (not (cstrike and secure) or proxy), so it keeps servers that are cstrike and secure and not proxies.

With `\nor\3` instead, the `nor` group ends after `secure`, and `\proxy\1` becomes a separate top-level condition. The filter then reads: cstrike and secure and proxy.

If `N` is not a number, is negative, or is larger than the number of pairs left in the enclosing group, the group takes every pair left. So `\nor\2\secure\1` at the end of a filter is the same as `\nor\1\secure\1`.

## collapse_addr_hash

`\collapse_addr_hash\1` lists only one server per IP address: the one with the lowest port that matches the rest of the filter. It only works at the top level of the filter. Inside a `nor` or `nand` group, and with a value other than `1`, it is ignored.

## Limits

The filter comes from the network, so its size is bounded:

- At most 64 conditions are read. `nor` and `nand` count as conditions, as do the conditions inside their groups. Skipped pairs do not count.
- Groups nest at most 8 deep.

When either limit is reached, the rest of the filter is ignored. The conditions read so far still apply.

## Worked examples

These examples were run against a server on `127.0.0.1:27010` with four registered game servers:

| Server | Address | `gamedir` | `map` | Type | OS | Players | Password | Secure | App id | `gametype` | `gamedata` | Name | Version |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| A | `127.0.0.1:59638` | `cstrike` | `de_dust2` | `d` | `l` | 5 / 16 | no | yes | 10 | `friendlyfire,hltv` | | `Dust2 Only EU` | `1.1.2.7` |
| B | `127.0.0.1:58408` | `cstrike` | `cs_office` | `l` | `w` | 0 / 12 | yes | no | | | | `Office practice` | `1.1.2.7` |
| C | `127.0.0.1:54648` | `tf` | `ctf_2fort` | `d` | `l` | 24 / 24 | no | yes | 440 | `ctf,increased_maxplayers` | | `2Fort 24/7` | `8622567` |
| D | `127.0.0.1:65476` | `valve` | `crossfire` | `p` | `l` | 3 / 8 | no | no | | | `dm,classic` | | `1.1.2.2` |

The client prints the addresses in the order the server sends them (by IP address, then port), then a count:

```text
>> LIST \gamedir\cstrike
127.0.0.1:58408
127.0.0.1:59638
2 servers
```

The table below gives each filter and the servers it returned.

| Filter | Result |
| --- | --- |
| (none) | A, B, C, D |
| `\gamedir\cstrike` | A, B |
| `\gamedir\CSTRIKE` | A, B |
| `\gamedir\cstrike\map\de_dust2` | A |
| `\dedicated\1` | A, C |
| `\dedicated\0` | A, B, C, D (ignored) |
| `\proxy\1` | D |
| `\secure\1` | A, C |
| `\linux\1` | A, C, D |
| `\password\0` | A, C, D |
| `\password\1` | B |
| `\empty\1` | A, C, D |
| `\full\1` | A, B, D |
| `\noplayers\1` | B |
| `\white\1` | none |
| `\foo\bar` | A, B, C, D (unknown key skipped) |
| `\appid\440` | C |
| `\appid\0` | none |
| `\appid\abc` | none |
| `\napp\440` | A, B, D |
| `\gametype\ctf` | C |
| `\gametype\ctf,hltv` | none |
| `\gamedata\dm,classic` | D |
| `\gamedataor\dm,ctf` | D |
| `\name_match\*24/7` | C |
| `\name_match\dust*` | A |
| `\version_match\1.1.2.*` | A, B, D |
| `\nor\2\gamedir\tf\map\de_dust2` | B, D |
| `\nor\2\secure\1` | B, D |
| `\nand\2\gamedir\cstrike\secure\1` | B, C, D |
| `\nand\0` | A, B, C, D |
| `\nor\3\nand\2\gamedir\cstrike\secure\1` | A |
| `\nor\4\nand\2\gamedir\cstrike\secure\1\proxy\1` | A |
| `\nor\3\nand\2\gamedir\cstrike\secure\1\proxy\1` | none |
| `\nor\1\nand\2\linux\1\secure\1` | none |
| `\gameaddr\127.0.0.1` | A, B, C, D |
| `\gameaddr\127.0.0.1:54648` | C |
| `\gameaddr\10.0.0.1` | none |
| `\collapse_addr_hash\1` | C (all four share one IP; C has the lowest port) |

Notes on the less obvious lines:

- `\nor\1\nand\2\linux\1\secure\1` returns nothing. The `nor` group holds one pair, the `nand`, which has no pairs left for its own group. An empty `nand` holds, so the `nor` fails for every server. Write `\nor\3` to include the `nand` group.
- `\nor\3\nand\2\gamedir\cstrike\secure\1\proxy\1` returns nothing for the same reason: `\proxy\1` falls outside the `nor` group and becomes a top-level condition that A does not meet.

## See also

- [Client](client.md)
- [Protocol](protocol.md)
- [Getting started](getting-started.md)
- [Operations](operations.md#troubleshooting)
