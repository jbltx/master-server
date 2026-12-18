package valve

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func FuzzParseListRequest(f *testing.F) {
	f.Add([]byte("\x31\xFF0.0.0.0:0\x00\x00"))
	f.Add([]byte("\x31\x03" + "1.2.3.4:27015\x00\\gamedir\\cstrike\x00"))
	f.Add([]byte("\x31\x03"))
	f.Add([]byte{0x31})
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := ParseListRequest(b)
		if err != nil || strings.ContainsRune(r.Filter, 0) {
			return
		}
		r2, err := ParseListRequest(r.Marshal())
		if err != nil || r2 != r {
			t.Fatalf("round trip %+v -> %+v, %v", r, r2, err)
		}
	})
}

func FuzzParseListResponse(f *testing.F) {
	f.Add(MarshalListResponse([]Endpoint{{[4]byte{1, 2, 3, 4}, 5}}, true))
	f.Add(MarshalListResponse(nil, false))
	f.Add([]byte{0xFF, 0xFF})
	f.Fuzz(func(t *testing.T, b []byte) {
		eps, final, err := ParseListResponse(b)
		if err != nil {
			return
		}
		eps2, final2, err := ParseListResponse(MarshalListResponse(eps, final))
		if err != nil || final2 != final || len(eps) != len(eps2) || (len(eps) > 0 && !reflect.DeepEqual(eps, eps2)) {
			t.Fatalf("round trip mismatch")
		}
	})
}

func FuzzParseRegistration(f *testing.F) {
	f.Add([]byte(sampleReg))
	f.Add([]byte("0\n\\challenge\\1\\map\\players\\players\\3\n\x00"))
	f.Add([]byte("0\n\\challenge"))
	f.Add([]byte("0\n\\protocol\\49\\challenge\\4161802725\\nat\\0\\appid\\10\\gametype\\a,b\\gamedata\\c\\name\\x"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := ParseRegistration(b)
		if err != nil {
			return
		}
		for _, v := range []string{s.GameDir, s.Map, string(s.OS), s.Type, s.Version, s.Product, s.Tags, s.GameData, s.Name} {
			if strings.ContainsAny(v, "\\\n\x00") {
				return
			}
		}
		s2, err := ParseRegistration(s.MarshalRegistration())
		if err != nil || s2 != s {
			t.Fatalf("round trip %+v -> %+v, %v", s, s2, err)
		}
	})
}

func FuzzParseChallengeResponse(f *testing.F) {
	f.Add(MarshalChallengeResponse(12345))
	f.Add(MarshalChallengeResponseEcho(12345, 0x87654321))
	f.Add([]byte{0xFF})
	f.Fuzz(func(t *testing.T, b []byte) {
		c, echo, hasEcho, err := ParseChallengeResponseEcho(b)
		if err != nil {
			return
		}
		want := MarshalChallengeResponse(c)
		if hasEcho {
			want = MarshalChallengeResponseEcho(c, echo)
		}
		if !bytes.Equal(want, b) {
			t.Fatalf("round trip mismatch for % X", b)
		}
		if c2, err := ParseChallengeResponse(b); err != nil || c2 != c {
			t.Fatalf("ParseChallengeResponse = %d, %v", c2, err)
		}
	})
}

func FuzzParseChallengeRequest(f *testing.F) {
	f.Add([]byte("q"))
	f.Add([]byte("q\xff"))
	f.Add([]byte("q\xff\x21\x43\x65\x87"))
	f.Add([]byte("q\xff\x21\x43\x65\x87\x00"))
	f.Add([]byte("b\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := ParseChallengeRequest(b)
		if err != nil {
			return
		}
		r2, err := ParseChallengeRequest(r.Marshal())
		if err != nil || r2 != r {
			t.Fatalf("round trip %+v -> %+v, %v", r, r2, err)
		}
		if !r.HasEcho && r.Echo != 0 {
			t.Fatalf("echo without HasEcho: %+v", r)
		}
	})
}

func FuzzParseFilter(f *testing.F) {
	f.Add(`\gamedir\cstrike\map\de_dust\secure\1\linux\1\empty\1\full\1`)
	f.Add(`\nor\3\map\de_aztec\nand\1\proxy\1\gametype\a,b\name_match\*x*y`)
	f.Add(`\gameaddr\1.2.3.4:27015\appid\10\napp\20\collapse_addr_hash\1`)
	f.Add(`\nor\99\nor\99\nor\99\nand\x\version_match\1.*\gamedataor\a`)
	f.Add(`\`)
	f.Add(`\\\\`)
	info := ServerInfo{GameDir: "cstrike", Map: "de_dust", Secure: true, OS: Linux, Players: 2, Max: 4,
		Region: RegionEurope, Type: "d", Version: "1.1.2.7", AppID: 10, Tags: "alltalk,secure",
		GameData: "a,b", Name: "My Server"}
	ep := Endpoint{[4]byte{1, 2, 3, 4}, 27015}
	f.Fuzz(func(t *testing.T, s string) {
		flt := ParseFilter(s)
		if n := countConds(flt.conds); n > maxFilterConditions {
			t.Fatalf("%d conditions", n)
		}
		if d := depthOf(flt.conds); d > maxFilterDepth {
			t.Fatalf("depth %d", d)
		}
		flt.Match(RegionAll, ep, info)
		flt.Match(RegionEurope, Endpoint{}, ServerInfo{})
		flt.CollapseAddr()
	})
}
