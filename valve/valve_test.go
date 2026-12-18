package valve

import (
	"bytes"
	"net"
	"reflect"
	"sort"
	"testing"
)

func mustEP(t testing.TB, s string) Endpoint {
	t.Helper()
	e, err := ParseEndpoint(s)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestParseEndpoint(t *testing.T) {
	tests := []struct {
		in   string
		want Endpoint
		ok   bool
	}{
		{"1.2.3.4:27015", Endpoint{[4]byte{1, 2, 3, 4}, 27015}, true},
		{"0.0.0.0:0", Endpoint{}, true},
		{"255.255.255.255:65535", Endpoint{[4]byte{255, 255, 255, 255}, 65535}, true},
		{"1.2.3.4", Endpoint{}, false},
		{"1.2.3.4:65536", Endpoint{}, false},
		{"1.2.3.4:-1", Endpoint{}, false},
		{"[::1]:5", Endpoint{}, false},
		{"[::ffff:1.2.3.4]:5", Endpoint{}, false},
		{"host:5", Endpoint{}, false},
		{"", Endpoint{}, false},
	}
	for _, tt := range tests {
		got, err := ParseEndpoint(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("ParseEndpoint(%q) = %v, %v", tt.in, got, err)
		}
		if tt.ok && got.String() != tt.in {
			t.Errorf("String() = %q, want %q", got.String(), tt.in)
		}
	}
}

func TestEndpointFromUDPAddr(t *testing.T) {
	tests := []struct {
		name string
		addr *net.UDPAddr
		want Endpoint
		ok   bool
	}{
		{"16-byte", &net.UDPAddr{IP: net.ParseIP("192.168.2.16"), Port: 27010}, Endpoint{[4]byte{0xC0, 0xA8, 0x02, 0x10}, 27010}, true},
		{"4-byte", &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1).To4(), Port: 1}, Endpoint{[4]byte{10, 0, 0, 1}, 1}, true},
		{"nil", nil, Endpoint{}, false},
		{"ipv6", &net.UDPAddr{IP: net.ParseIP("::1"), Port: 1}, Endpoint{}, false},
		{"nil IP", &net.UDPAddr{Port: 1}, Endpoint{}, false},
	}
	for _, tt := range tests {
		got, err := EndpointFromUDPAddr(tt.addr)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("%s: got %v, %v", tt.name, got, err)
		}
	}
	e := Endpoint{[4]byte{0xC0, 0xA8, 0x02, 0x10}, 27010}
	back, err := EndpointFromUDPAddr(e.UDPAddr())
	if err != nil || back != e {
		t.Errorf("UDPAddr round trip: %v, %v", back, err)
	}
}

func TestEndpointKey(t *testing.T) {
	a := mustEP(t, "10.0.0.1:27015")
	b := mustEP(t, "10.0.0.2:27015")
	if a.Key() == b.Key() {
		t.Error("keys differ only in last octet must differ")
	}
	if (Endpoint{}).Key() != 0 {
		t.Error("zero endpoint key must be 0")
	}
	eps := []Endpoint{
		mustEP(t, "10.0.0.2:1"), mustEP(t, "10.0.0.1:65535"), mustEP(t, "9.255.255.255:65535"),
		mustEP(t, "10.0.0.1:2"), mustEP(t, "0.0.0.0:0"), mustEP(t, "255.255.255.255:65535"),
	}
	want := []string{"0.0.0.0:0", "9.255.255.255:65535", "10.0.0.1:2", "10.0.0.1:65535", "10.0.0.2:1", "255.255.255.255:65535"}
	sort.Slice(eps, func(i, j int) bool { return eps[i].Key() < eps[j].Key() })
	for i, e := range eps {
		if e.String() != want[i] {
			t.Errorf("order[%d] = %v, want %s", i, e, want[i])
		}
		if EndpointFromKey(e.Key()) != e {
			t.Errorf("EndpointFromKey(%v.Key()) mismatch", e)
		}
	}
	if got := mustEP(t, "1.2.3.4:258").Bytes(); !bytes.Equal(got, []byte{1, 2, 3, 4, 1, 2}) {
		t.Errorf("Bytes() = % X", got)
	}
	if !(Endpoint{}).IsZero() || a.IsZero() {
		t.Error("IsZero wrong")
	}
}

func TestListRequest(t *testing.T) {
	seed := mustEP(t, "1.2.3.4:27015")
	tests := []struct {
		name string
		in   []byte
		want ListRequest
		ok   bool
	}{
		{"full", []byte("\x31\x03" + "1.2.3.4:27015\x00\\gamedir\\cstrike\x00"), ListRequest{RegionEurope, seed, `\gamedir\cstrike`}, true},
		{"no final terminator", []byte("\x31\x03" + "1.2.3.4:27015\x00\\map\\x"), ListRequest{RegionEurope, seed, `\map\x`}, true},
		{"no filter", []byte("\x31\xFF" + "1.2.3.4:27015\x00"), ListRequest{RegionAll, seed, ""}, true},
		{"no terminators", []byte("\x31\xFF" + "1.2.3.4:27015"), ListRequest{RegionAll, seed, ""}, true},
		{"empty seed", []byte("\x31\xFF\x00\x00"), ListRequest{RegionAll, Endpoint{}, ""}, true},
		{"region only", []byte("\x31\x01"), ListRequest{RegionUSWestCoast, Endpoint{}, ""}, true},
		{"too short", []byte{0x31}, ListRequest{}, false},
		{"bad header", []byte("\x30\xFF0.0.0.0:0\x00"), ListRequest{}, false},
		{"bad seed", []byte("\x31\xFFnope\x00"), ListRequest{}, false},
	}
	for _, tt := range tests {
		got, err := ParseListRequest(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("%s: got %+v, %v", tt.name, got, err)
		}
	}
	for _, r := range []ListRequest{{RegionAll, Endpoint{}, ""}, {RegionAsia, seed, `\secure\1\map\de_dust`}} {
		got, err := ParseListRequest(r.Marshal())
		if err != nil || got != r {
			t.Errorf("round trip %+v: %+v, %v", r, got, err)
		}
	}
	if m := (ListRequest{Region: RegionAll}).Marshal(); !bytes.Equal(m, []byte("\x31\xFF0.0.0.0:0\x00\x00")) {
		t.Errorf("first request = %q", m)
	}
}

func TestListResponse(t *testing.T) {
	a, b := mustEP(t, "1.2.3.4:27015"), mustEP(t, "5.6.7.8:1")
	hdr := string(listResponseHeader)
	ent := func(e Endpoint) string { return string(e.Bytes()) }
	tests := []struct {
		name  string
		in    string
		want  []Endpoint
		final bool
		ok    bool
	}{
		{"empty", hdr, nil, false, true},
		{"only terminator", hdr + "\x00\x00\x00\x00\x00\x00", nil, true, true},
		{"two final", hdr + ent(a) + ent(b) + "\x00\x00\x00\x00\x00\x00", []Endpoint{a, b}, true, true},
		{"two not final", hdr + ent(a) + ent(b), []Endpoint{a, b}, false, true},
		{"terminator in middle", hdr + ent(a) + "\x00\x00\x00\x00\x00\x00" + ent(b), []Endpoint{a}, true, true},
		{"bad header", "\xFF\xFF\xFF\xFF\x67\x0A" + ent(a), nil, false, false},
		{"short header", "\xFF\xFF", nil, false, false},
		{"body not multiple of 6", hdr + ent(a) + "\x01", nil, false, false},
	}
	for _, tt := range tests {
		got, final, err := ParseListResponse([]byte(tt.in))
		if (err == nil) != tt.ok || final != tt.final || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, %v, %v", tt.name, got, final, err)
		}
	}
	for _, final := range []bool{true, false} {
		got, f, err := ParseListResponse(MarshalListResponse([]Endpoint{a, b}, final))
		if err != nil || f != final || !reflect.DeepEqual(got, []Endpoint{a, b}) {
			t.Errorf("round trip final=%v: %v %v %v", final, got, f, err)
		}
	}
}

func TestChallenge(t *testing.T) {
	if !bytes.Equal(MarshalChallengeRequest(), []byte{0x71}) {
		t.Error("challenge request")
	}
	for _, c := range []int32{0, 1, -1, 12345, 1 << 30, -1 << 31} {
		got, err := ParseChallengeResponse(MarshalChallengeResponse(c))
		if err != nil || got != c {
			t.Errorf("round trip %d: %d, %v", c, got, err)
		}
	}
	if m := MarshalChallengeResponse(0x01020304); !bytes.Equal(m, []byte{0xFF, 0xFF, 0xFF, 0xFF, 0x73, 0x0A, 4, 3, 2, 1}) {
		t.Errorf("challenge response = % X", m)
	}
	for _, bad := range [][]byte{nil, {0xFF, 0xFF, 0xFF, 0xFF, 0x73, 0x0A, 1, 2, 3}, {0xFF, 0xFF, 0xFF, 0xFF, 0x66, 0x0A, 1, 2, 3, 4}, {0xFF, 0xFF, 0xFF, 0xFF, 0x73, 0x0A, 1, 2, 3, 4, 5}} {
		if _, err := ParseChallengeResponse(bad); err == nil {
			t.Errorf("% X: want error", bad)
		}
	}
}

const sampleReg = "0\n\\protocol\\7\\challenge\\12345\\players\\1\\max\\4\\bots\\0\\gamedir\\cstrike\\map\\de_dust\\password\\0\\os\\l\\lan\\0\\region\\255\\type\\d\\secure\\0\\version\\1.0.0.28\\product\\cstrike\n"

func TestParseRegistration(t *testing.T) {
	sample := ServerInfo{Protocol: 7, Challenge: 12345, Players: 1, Max: 4, GameDir: "cstrike", Map: "de_dust",
		OS: Linux, Region: RegionAll, Type: "d", Version: "1.0.0.28", Product: "cstrike"}
	tests := []struct {
		name string
		in   string
		want ServerInfo
		ok   bool
	}{
		{"sample", sampleReg, sample, true},
		{"trailing zeros", sampleReg + "\x00\x00", sample, true},
		{"no trailing newline", sampleReg[:len(sampleReg)-1], sample, true},
		{"only challenge", "0\n\\challenge\\5", ServerInfo{Challenge: 5, Region: RegionAll}, true},
		{"map value equals key", "0\n\\challenge\\1\\map\\players\\players\\3\n", ServerInfo{Challenge: 1, Map: "players", Players: 3, Region: RegionAll}, true},
		{"booleans", "0\n\\challenge\\1\\password\\1\\lan\\1\\secure\\1\\region\\3\\os\\w", ServerInfo{Challenge: 1, Password: true, Lan: true, Secure: true, Region: RegionEurope, OS: Windows}, true},
		{"boolean not 1", "0\n\\challenge\\1\\secure\\true\\lan\\2", ServerInfo{Challenge: 1, Region: RegionAll}, true},
		{"unknown key", "0\n\\challenge\\1\\foo\\bar\\dedicated\\1", ServerInfo{Challenge: 1, Region: RegionAll}, true},
		{"unsigned challenge 2^31", "0\n\\challenge\\2147483648", ServerInfo{Challenge: -2147483648, Region: RegionAll}, true},
		{"unsigned challenge max", "0\n\\challenge\\4294967295", ServerInfo{Challenge: -1, Region: RegionAll}, true},
		{"unsigned challenge 3e9", "0\n\\challenge\\3000000000", ServerInfo{Challenge: int32(-1294967296), Region: RegionAll}, true},
		{"challenge above range", "0\n\\challenge\\4294967296", ServerInfo{}, false},
		{"negative challenge", "0\n\\challenge\\-2147483648", ServerInfo{Challenge: -2147483648, Region: RegionAll}, true},
		{"challenge below range", "0\n\\challenge\\-2147483649", ServerInfo{}, false},
		{"upper-case os", "0\n\\challenge\\1\\os\\L", ServerInfo{Challenge: 1, OS: Linux, Region: RegionAll}, true},
		{"missing challenge", "0\n\\protocol\\7\\players\\1\n", ServerInfo{}, false},
		{"challenge as map value only", "0\n\\map\\challenge\\players\\1", ServerInfo{}, false},
		{"bad integer", "0\n\\challenge\\abc", ServerInfo{}, false},
		{"bad players", "0\n\\challenge\\1\\players\\x", ServerInfo{}, false},
		{"int overflow", "0\n\\challenge\\1\\players\\2147483648", ServerInfo{}, false},
		{"region overflow", "0\n\\challenge\\1\\region\\256", ServerInfo{}, false},
		{"empty integer", "0\n\\challenge\\", ServerInfo{}, false},
		{"bad header", "1\n\\challenge\\1", ServerInfo{}, false},
		{"empty", "", ServerInfo{}, false},
	}
	for _, tt := range tests {
		got, err := ParseRegistration([]byte(tt.in))
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("%s: got %+v, %v", tt.name, got, err)
		}
	}
	up, err := ParseRegistration([]byte("0\n\\challenge\\1\\os\\L"))
	if err != nil || !ParseFilter(`\linux\1`).Match(RegionAll, up) {
		t.Errorf("upper-case os not matched by linux filter: %+v, %v", up, err)
	}
	for _, s := range []ServerInfo{sample, {Challenge: -3, Region: RegionAfrica, Secure: true, Lan: true, Password: true, Bots: 2}} {
		got, err := ParseRegistration(s.MarshalRegistration())
		if err != nil || got != s {
			t.Errorf("round trip %+v: %+v, %v", s, got, err)
		}
	}
	if got := string(sample.MarshalRegistration()); got != sampleReg {
		t.Errorf("MarshalRegistration = %q", got)
	}
}

func TestIsQuit(t *testing.T) {
	tests := []struct {
		in   []byte
		want bool
	}{
		{[]byte{0x62, 0x0A}, true},
		{[]byte{0x62, 0x0A, 0x00}, true},
		{MarshalQuit(), true},
		{nil, false},
		{[]byte{0x62}, false},
		{[]byte{0x62, 0x0B}, false},
		{[]byte{0x63, 0x0A}, false},
		{[]byte{0x62, 0x0A, 0x01}, false},
		{[]byte{0x62, 0x0A, 0x00, 0x00}, false},
	}
	for _, tt := range tests {
		if got := IsQuit(tt.in); got != tt.want {
			t.Errorf("IsQuit(% X) = %v", tt.in, got)
		}
	}
}

func TestFilter(t *testing.T) {
	base := ServerInfo{GameDir: "cstrike", Map: "de_dust", Secure: true, OS: Linux, Players: 2, Max: 4, Region: RegionEurope}
	with := func(f func(*ServerInfo)) ServerInfo { s := base; f(&s); return s }
	tests := []struct {
		name   string
		filter string
		region Region
		info   ServerInfo
		want   bool
	}{
		{"zero all", "", RegionAll, ServerInfo{}, true},
		{"region match", "", RegionEurope, base, true},
		{"region mismatch", "", RegionAsia, base, false},
		{"all regions", "", RegionAll, with(func(s *ServerInfo) { s.Region = RegionAsia }), true},
		{"gamedir match ci", `\gamedir\CStrike`, RegionAll, base, true},
		{"gamedir mismatch", `\gamedir\tf`, RegionAll, base, false},
		{"map match ci", `\map\DE_DUST`, RegionAll, base, true},
		{"map mismatch", `\map\de_inferno`, RegionAll, base, false},
		{"secure ok", `\secure\1`, RegionAll, base, true},
		{"secure fail", `\secure\1`, RegionAll, with(func(s *ServerInfo) { s.Secure = false }), false},
		{"secure 0 ignored", `\secure\0`, RegionAll, with(func(s *ServerInfo) { s.Secure = false }), true},
		{"linux ok", `\linux\1`, RegionAll, base, true},
		{"linux fail", `\linux\1`, RegionAll, with(func(s *ServerInfo) { s.OS = Windows }), false},
		{"linux 0 ignored", `\linux\0`, RegionAll, with(func(s *ServerInfo) { s.OS = Windows }), true},
		{"empty ok", `\empty\1`, RegionAll, base, true},
		{"empty fail", `\empty\1`, RegionAll, with(func(s *ServerInfo) { s.Players = 0 }), false},
		{"empty 0 ignored", `\empty\0`, RegionAll, with(func(s *ServerInfo) { s.Players = 0 }), true},
		{"full ok", `\full\1`, RegionAll, base, true},
		{"full fail", `\full\1`, RegionAll, with(func(s *ServerInfo) { s.Players = 4 }), false},
		{"full 0 ignored", `\full\0`, RegionAll, with(func(s *ServerInfo) { s.Players = 4 }), true},
		{"unknown keys skipped", `\napp\500\gamedir\cstrike\dedicated\1`, RegionAll, base, true},
		{"unknown key value not a key", `\foo\map\gamedir\tf`, RegionAll, base, false},
		{"combined", `\gamedir\cstrike\map\de_dust\secure\1\linux\1\empty\1\full\1`, RegionEurope, base, true},
	}
	for _, tt := range tests {
		if got := ParseFilter(tt.filter).Match(tt.region, tt.info); got != tt.want {
			t.Errorf("%s: Match = %v", tt.name, got)
		}
	}
}
