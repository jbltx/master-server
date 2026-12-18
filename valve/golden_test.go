package valve

import (
	"bytes"
	"testing"
)

// Golden tests: fixed bytes taken from open-source implementations of the
// protocol. Each test names the project and file its bytes come from.

// The challenge number in the reply is little-endian.
// Source: FWGS/xash3d-master, crates/xash3d-protocol/src/net/master.rs,
// test challenge_response_old decodes "\xff\xff\xff\xffs\n\x78\x56\x34\x12"
// as challenge 0x12345678. FWGS/pymaster, pymaster.py, writes it with
// pack('I', ...) under a "little endian challenge" comment.
func TestGoldenChallengeResponseLittleEndian(t *testing.T) {
	wire := []byte("\xff\xff\xff\xffs\n\x78\x56\x34\x12")
	if got := MarshalChallengeResponse(0x12345678); !bytes.Equal(got, wire) {
		t.Errorf("MarshalChallengeResponse = % X, want % X", got, wire)
	}
	c, echo, hasEcho, err := ParseChallengeResponseEcho(wire)
	if err != nil || c != 0x12345678 || hasEcho || echo != 0 {
		t.Errorf("ParseChallengeResponseEcho = %#x, %#x, %v, %v", c, echo, hasEcho, err)
	}
}

// The bare 'q' is the plain challenge request. Masters written for Valve's
// servers, anzz1/hlmaster (hlmaster.c) and wtrsltnk/hlmaster
// (src/HLMaster.cpp), dispatch on the first byte alone and answer with a
// 10-byte challenge reply; Xash3D FWGS sends the longer forms tested below.
func TestGoldenChallengeRequestValve(t *testing.T) {
	wire := []byte("q")
	r, err := ParseChallengeRequest(wire)
	if err != nil || r.HasEcho {
		t.Fatalf("ParseChallengeRequest(%q) = %+v, %v", wire, r, err)
	}
	if !bytes.Equal(r.Marshal(), wire) || !bytes.Equal(MarshalChallengeRequest(), wire) {
		t.Errorf("Marshal = % X", r.Marshal())
	}
}

// Older Xash engines send "q\xff" alone. Source: FWGS/xash3d-master,
// crates/xash3d-protocol/src/net/server.rs, test challenge_old.
func TestGoldenChallengeRequestXashOld(t *testing.T) {
	r, err := ParseChallengeRequest([]byte("q\xff"))
	if err != nil || r.HasEcho {
		t.Errorf("ParseChallengeRequest = %+v, %v", r, err)
	}
}

// Xash3D FWGS sends "q\xff" and a little-endian number of its own, and
// expects it back after the master's challenge, in a 14-byte reply.
// Sources: FWGS/xash3d-fwgs, engine/common/protocol.h (S2M_HEARTBEAT is
// "q\xff") and engine/common/masterlist.c (NET_AnnounceToMaster writes the
// number with MSG_WriteDword); engine/server/sv_main.c reads the master
// challenge then that number from the reply. FWGS/pymaster, pymaster.py,
// reads it with unpack('<I', data[2:]) from a 6-byte request and appends it
// with pack('I', ...) after its own challenge. FWGS/xash3d-master,
// crates/xash3d-protocol/src/net/master.rs, encodes both with put_u32_le.
func TestGoldenChallengeXashEcho(t *testing.T) {
	req := []byte("q\xff\x21\x43\x65\x87")
	r, err := ParseChallengeRequest(req)
	if err != nil || !r.HasEcho || r.Echo != 0x87654321 {
		t.Fatalf("ParseChallengeRequest = %+v, %v", r, err)
	}
	if !bytes.Equal(r.Marshal(), req) {
		t.Errorf("Marshal = % X", r.Marshal())
	}
	reply := []byte("\xff\xff\xff\xffs\n\x78\x56\x34\x12\x21\x43\x65\x87")
	if got := MarshalChallengeResponseEcho(0x12345678, 0x87654321); !bytes.Equal(got, reply) {
		t.Errorf("MarshalChallengeResponseEcho = % X, want % X", got, reply)
	}
	c, echo, hasEcho, err := ParseChallengeResponseEcho(reply)
	if err != nil || c != 0x12345678 || echo != 0x87654321 || !hasEcho {
		t.Errorf("ParseChallengeResponseEcho = %#x, %#x, %v, %v", c, echo, hasEcho, err)
	}
	if c, err := ParseChallengeResponse(reply); err != nil || c != 0x12345678 {
		t.Errorf("ParseChallengeResponse = %#x, %v", c, err)
	}
}

// A Xash registration: protocol 48, an unsigned challenge above MaxInt32, a
// nat key, and no trailing newline. Source: FWGS/xash3d-master,
// crates/xash3d-protocol/src/net/server.rs, test server_add_bots_is_a_number.
// FWGS/xash3d-fwgs, engine/server/sv_main.c, prints the challenge with %u.
func TestGoldenRegistrationXash(t *testing.T) {
	wire := "0\n\\protocol\\48\\challenge\\4161802725\\players\\0\\max\\32\\bots\\3\\gamedir\\valve" +
		"\\map\\rats_bathroom\\type\\d\\password\\0\\os\\l\\secure\\0\\lan\\0\\version\\0.19.4" +
		"\\region\\255\\product\\valve\\nat\\0"
	want := ServerInfo{Protocol: 48, Challenge: int32(-133164571), Max: 32, Bots: 3, GameDir: "valve",
		Map: "rats_bathroom", Type: "d", OS: Linux, Version: "0.19.4", Region: RegionAll, Product: "valve"}
	got, err := ParseRegistration([]byte(wire))
	if err != nil || got != want {
		t.Errorf("ParseRegistration = %+v, %v", got, err)
	}
	if uint32(got.Challenge) != 4161802725 {
		t.Errorf("challenge bits = %d", uint32(got.Challenge))
	}
}

// The same registration with and without a trailing newline. Source:
// FWGS/xash3d-master, crates/xash3d-protocol/src/net/server.rs, test
// server_add_ends_with_nl, which decodes both and comments that old Xash3D
// engines omit the newline while GoldSrc and Source add it.
func TestGoldenRegistrationTrailingNewline(t *testing.T) {
	wire := "0\n\\protocol\\48\\challenge\\1680337211\\players\\1\\max\\8\\bots\\0\\gamedir\\cstrike" +
		"\\map\\cs_assault\\type\\d\\password\\0\\os\\l\\secure\\0\\lan\\0\\version\\0.17.1" +
		"\\region\\255\\product\\cstrike"
	want := ServerInfo{Protocol: 48, Challenge: 1680337211, Players: 1, Max: 8, GameDir: "cstrike",
		Map: "cs_assault", Type: "d", OS: Linux, Version: "0.17.1", Region: RegionAll, Product: "cstrike"}
	for _, w := range []string{wire, wire + "\n"} {
		got, err := ParseRegistration([]byte(w))
		if err != nil || got != want {
			t.Errorf("ParseRegistration(%q) = %+v, %v", w, got, err)
		}
	}
}

// The protocol number is never validated: masters accept 47 and 48, and
// Xash3D FWGS sends 49; other values are accepted as well. Sources: anzz1/hlmaster, hlmaster.c (checks for
// 47 or 48); FWGS/xash3d-fwgs, engine/common/protocol.h (PROTOCOL_VERSION 49)
// and engine/server/sv_main.c (writes protocol, nat, and %u challenge).
func TestGoldenRegistrationProtocols(t *testing.T) {
	for _, p := range []string{"46", "47", "48", "49", "7", "0"} {
		wire := "0\n\\protocol\\" + p + "\\challenge\\4294967295\\nat\\1"
		got, err := ParseRegistration([]byte(wire))
		if err != nil || got.Challenge != -1 {
			t.Errorf("protocol %s: %+v, %v", p, got, err)
		}
	}
}

// Xash3D FWGS prints the challenge unsigned (%u in FWGS/xash3d-fwgs,
// engine/server/sv_main.c). A signed rendering of the same 32 bits is
// accepted as well and decodes to the same value.
func TestGoldenRegistrationSignedChallenge(t *testing.T) {
	a, err1 := ParseRegistration([]byte("0\n\\challenge\\-133164571\n"))
	b, err2 := ParseRegistration([]byte("0\n\\challenge\\4161802725"))
	if err1 != nil || err2 != nil || a.Challenge != b.Challenge {
		t.Errorf("signed %d (%v), unsigned %d (%v)", a.Challenge, err1, b.Challenge, err2)
	}
}

// The quit packet. Xash3D FWGS sends the 2 bytes "b\n": FWGS/xash3d-fwgs,
// engine/common/protocol.h (S2M_SHUTDOWN "\x62\x0a") and
// engine/common/masterlist.c (sent with length 2). FWGS/pymaster,
// protocol.py, matches the same prefix. The 3-byte form with a trailing zero
// is accepted for engines that send the C string with its terminator.
func TestGoldenQuit(t *testing.T) {
	for _, wire := range []string{"b\n", "b\n\x00"} {
		if !IsQuit([]byte(wire)) {
			t.Errorf("IsQuit(%q) = false", wire)
		}
	}
	if !bytes.Equal(MarshalQuit(), []byte("b\n")) {
		t.Errorf("MarshalQuit = % X", MarshalQuit())
	}
}

// The gametype filter is documented as matching servers that hold all the
// given tags (serverstf/python-valve, valve/source/master_server.py). The
// registration key of the same name is accepted to feed it.
func TestGoldenGameTypeTags(t *testing.T) {
	info, err := ParseRegistration([]byte("0\n\\challenge\\1\\gametype\\alltalk,increased_maxplayers\n"))
	if err != nil || info.Tags != "alltalk,increased_maxplayers" {
		t.Fatalf("ParseRegistration = %+v, %v", info, err)
	}
	if !ParseFilter(`\gametype\increased_maxplayers,alltalk`).Match(RegionAll, Endpoint{}, info) {
		t.Error("gametype filter did not match")
	}
}

// The standard registration, without the optional keys, is unchanged.
func TestGoldenMarshalRegistrationStandard(t *testing.T) {
	s, err := ParseRegistration([]byte(sampleReg))
	if err != nil || string(s.MarshalRegistration()) != sampleReg {
		t.Errorf("MarshalRegistration = %q, %v", s.MarshalRegistration(), err)
	}
}
