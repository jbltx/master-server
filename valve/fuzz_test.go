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
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := ParseRegistration(b)
		if err != nil {
			return
		}
		for _, v := range []string{s.GameDir, s.Map, string(s.OS), s.Type, s.Version, s.Product} {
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
	f.Add([]byte{0xFF})
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := ParseChallengeResponse(b)
		if err != nil {
			return
		}
		if !bytes.Equal(MarshalChallengeResponse(c), b) {
			t.Fatalf("round trip mismatch for % X", b)
		}
	})
}

func FuzzParseFilter(f *testing.F) {
	f.Add(`\gamedir\cstrike\map\de_dust\secure\1\linux\1\empty\1\full\1`)
	f.Add(`\`)
	f.Add(`\\\\`)
	f.Fuzz(func(t *testing.T, s string) {
		ParseFilter(s).Match(RegionAll, ServerInfo{})
	})
}
