package valve

import (
	"strings"
	"testing"
)

func TestFilter(t *testing.T) {
	ep := Endpoint{[4]byte{1, 2, 3, 4}, 27015}
	base := ServerInfo{GameDir: "cstrike", Map: "de_dust", Secure: true, OS: Linux, Players: 2, Max: 4,
		Region: RegionEurope, Type: "d", Version: "1.1.2.7", AppID: 10, Tags: " alltalk, Secure ,,ff",
		GameData: "a,b", Name: "My Server"}
	with := func(f func(*ServerInfo)) ServerInfo { s := base; f(&s); return s }
	none := ServerInfo{Region: RegionAll}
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

		{"dedicated ok", `\dedicated\1`, RegionAll, base, true},
		{"dedicated upper", `\dedicated\1`, RegionAll, with(func(s *ServerInfo) { s.Type = "D" }), true},
		{"dedicated fail", `\dedicated\1`, RegionAll, with(func(s *ServerInfo) { s.Type = "l" }), false},
		{"dedicated 0 ignored", `\dedicated\0`, RegionAll, with(func(s *ServerInfo) { s.Type = "l" }), true},
		{"proxy ok", `\proxy\1`, RegionAll, with(func(s *ServerInfo) { s.Type = "P" }), true},
		{"proxy fail", `\proxy\1`, RegionAll, base, false},
		{"proxy 0 ignored", `\proxy\0`, RegionAll, base, true},
		{"secure ok", `\secure\1`, RegionAll, base, true},
		{"secure fail", `\secure\1`, RegionAll, with(func(s *ServerInfo) { s.Secure = false }), false},
		{"secure 0 ignored", `\secure\0`, RegionAll, with(func(s *ServerInfo) { s.Secure = false }), true},
		{"linux ok", `\linux\1`, RegionAll, base, true},
		{"linux fail", `\linux\1`, RegionAll, with(func(s *ServerInfo) { s.OS = Windows }), false},
		{"linux 0 ignored", `\linux\0`, RegionAll, with(func(s *ServerInfo) { s.OS = Windows }), true},
		{"password 0 ok", `\password\0`, RegionAll, base, true},
		{"password 0 fail", `\password\0`, RegionAll, with(func(s *ServerInfo) { s.Password = true }), false},
		{"password 1 ok", `\password\1`, RegionAll, with(func(s *ServerInfo) { s.Password = true }), true},
		{"password 1 fail", `\password\1`, RegionAll, base, false},
		{"password 2 ignored", `\password\2`, RegionAll, base, true},
		{"empty ok", `\empty\1`, RegionAll, base, true},
		{"empty fail", `\empty\1`, RegionAll, with(func(s *ServerInfo) { s.Players = 0 }), false},
		{"empty 0 ignored", `\empty\0`, RegionAll, with(func(s *ServerInfo) { s.Players = 0 }), true},
		{"full ok", `\full\1`, RegionAll, base, true},
		{"full fail", `\full\1`, RegionAll, with(func(s *ServerInfo) { s.Players = 4 }), false},
		{"full 0 ignored", `\full\0`, RegionAll, with(func(s *ServerInfo) { s.Players = 4 }), true},
		{"noplayers ok", `\noplayers\1`, RegionAll, with(func(s *ServerInfo) { s.Players = 0 }), true},
		{"noplayers fail", `\noplayers\1`, RegionAll, base, false},
		{"noplayers 0 ignored", `\noplayers\0`, RegionAll, base, true},
		{"white never", `\white\1`, RegionAll, base, false},
		{"white 0 ignored", `\white\0`, RegionAll, base, true},
		{"gamedir match ci", `\gamedir\CStrike`, RegionAll, base, true},
		{"gamedir mismatch", `\gamedir\tf`, RegionAll, base, false},
		{"map match ci", `\map\DE_DUST`, RegionAll, base, true},
		{"map mismatch", `\map\de_inferno`, RegionAll, base, false},
		{"appid ok", `\appid\10`, RegionAll, base, true},
		{"appid fail", `\appid\20`, RegionAll, base, false},
		{"appid not sent", `\appid\0`, RegionAll, none, false},
		{"appid invalid", `\appid\x`, RegionAll, base, false},
		{"napp ok", `\napp\20`, RegionAll, base, true},
		{"napp fail", `\napp\10`, RegionAll, base, false},
		{"nappid fail", `\nappid\10`, RegionAll, base, false},
		{"napp not sent", `\napp\10`, RegionAll, none, true},
		{"napp invalid", `\napp\ten`, RegionAll, base, false},
		{"gametype one", `\gametype\ALLTALK`, RegionAll, base, true},
		{"gametype all", `\gametype\ff, secure`, RegionAll, base, true},
		{"gametype missing tag", `\gametype\alltalk,hardcore`, RegionAll, base, false},
		{"gametype not sent", `\gametype\alltalk`, RegionAll, none, false},
		{"gamedata all", `\gamedata\b,a`, RegionAll, base, true},
		{"gamedata fail", `\gamedata\a,c`, RegionAll, base, false},
		{"gamedata not sent", `\gamedata\a`, RegionAll, none, false},
		{"gamedataor one", `\gamedataor\c,b`, RegionAll, base, true},
		{"gamedataor none", `\gamedataor\c,d`, RegionAll, base, false},
		{"gamedataor not sent", `\gamedataor\a`, RegionAll, none, false},
		{"name_match ok", `\name_match\my*`, RegionAll, base, true},
		{"name_match fail", `\name_match\other*`, RegionAll, base, false},
		{"name_match not sent", `\name_match\*`, RegionAll, none, false},
		{"version_match ok", `\version_match\1.1.*`, RegionAll, base, true},
		{"version_match fail", `\version_match\1.6*`, RegionAll, base, false},
		{"version_match not sent", `\version_match\*`, RegionAll, none, false},
		{"gameaddr ip", `\gameaddr\1.2.3.4`, RegionAll, base, true},
		{"gameaddr ip fail", `\gameaddr\1.2.3.5`, RegionAll, base, false},
		{"gameaddr ip:port", `\gameaddr\1.2.3.4:27015`, RegionAll, base, true},
		{"gameaddr port fail", `\gameaddr\1.2.3.4:27016`, RegionAll, base, false},
		{"gameaddr malformed", `\gameaddr\1.2.3`, RegionAll, base, false},
		{"gameaddr bad port", `\gameaddr\1.2.3.4:x`, RegionAll, base, false},
		{"gameaddr ipv6", `\gameaddr\::1`, RegionAll, base, false},
		{"gameaddr empty", `\gameaddr\`, RegionAll, base, false},
		{"collapse true", `\collapse_addr_hash\1`, RegionAll, base, true},

		{"unknown keys skipped", `\foo\500\gamedir\cstrike\bar\1`, RegionAll, base, true},
		{"unknown key value not a key", `\foo\map\gamedir\tf`, RegionAll, base, false},
		{"combined", `\gamedir\cstrike\map\de_dust\secure\1\linux\1\empty\1\full\1`, RegionEurope, base, true},

		{"nor 1 rejects", `\nor\1\map\de_dust`, RegionAll, base, false},
		{"nor 1 accepts", `\nor\1\map\de_aztec`, RegionAll, base, true},
		{"nor several any", `\nor\2\map\de_aztec\secure\1`, RegionAll, base, false},
		{"nor several none", `\nor\2\map\de_aztec\proxy\1`, RegionAll, base, true},
		{"nand 1 rejects", `\nand\1\map\de_dust`, RegionAll, base, false},
		{"nand several all", `\nand\2\map\de_dust\secure\1`, RegionAll, base, false},
		{"nand several some", `\nand\2\map\de_dust\proxy\1`, RegionAll, base, true},
		{"nor count limits group", `\nor\1\map\de_aztec\secure\1`, RegionAll, with(func(s *ServerInfo) { s.Secure = false }), false},
		{"nested one level", `\nor\3\map\de_aztec\nand\1\secure\1`, RegionAll, base, true},
		{"nested one level rejects", `\nor\3\map\de_aztec\nand\1\proxy\1`, RegionAll, base, false},
		{"nested two levels", `\nand\4\secure\1\nor\2\nor\1\map\de_dust`, RegionAll, base, false},
		{"nested two levels accepts", `\nand\4\secure\1\nor\2\nor\1\map\de_aztec`, RegionAll, base, true},
		{"nested then top", `\nor\2\nor\1\map\de_aztec\gamedir\tf`, RegionAll, base, false},
		{"N too large", `\nor\9\map\de_aztec\proxy\1`, RegionAll, base, true},
		{"N too large rejects", `\nor\9\map\de_aztec\secure\1`, RegionAll, base, false},
		{"N zero nor", `\nor\0\map\de_aztec`, RegionAll, base, false},
		{"N zero nand", `\nand\0`, RegionAll, base, true},
		{"N missing", `\nor`, RegionAll, base, true},
		{"N missing takes rest", `\nor\\map\de_dust`, RegionAll, base, false},
		{"N non-numeric", `\nor\x\map\de_dust`, RegionAll, base, false},
		{"N negative", `\nand\-1\map\de_dust\secure\1`, RegionAll, base, false},
		{"unknown inside group", `\nor\2\foo\1\map\de_aztec`, RegionAll, base, true},
		{"unknown counted inside group", `\nor\1\foo\1\map\de_aztec`, RegionAll, base, false},
		{"group of only unknown", `\nand\1\foo\bar`, RegionAll, base, true},
		{"ignored bool inside group", `\nor\1\secure\0`, RegionAll, base, true},
		{"collapse inside group", `\nand\1\collapse_addr_hash\1`, RegionAll, base, true},
	}
	for _, tt := range tests {
		if got := ParseFilter(tt.filter).Match(tt.region, ep, tt.info); got != tt.want {
			t.Errorf("%s: %q Match = %v", tt.name, tt.filter, got)
		}
	}
}

func TestMatchPattern(t *testing.T) {
	tests := []struct {
		p, s string
		want bool
	}{
		{"*", "", true},
		{"*", "abc", true},
		{"**", "abc", true},
		{"***", "", true},
		{"", "", true},
		{"", "a", false},
		{"a*", "abc", true},
		{"a*", "a", true},
		{"a*", "ba", false},
		{"*a", "cba", true},
		{"*a", "ab", false},
		{"a*b*c", "abc", true},
		{"a*b*c", "axxbyyc", true},
		{"a*b*c", "acb", false},
		{"a*b*c", "abcbc", true},
		{"a*a", "a", false},
		{"a*a", "aa", true},
		{"abc", "abc", true},
		{"abc", "abcd", false},
		{"a?c", "abc", false},
		{"a?c", "a?c", true},
		{"[a]", "[a]", true},
	}
	for _, tt := range tests {
		if got := matchPattern(tt.p, tt.s); got != tt.want {
			t.Errorf("matchPattern(%q, %q) = %v", tt.p, tt.s, got)
		}
	}
	info := ServerInfo{Name: "My SERVER", Version: "1.1.2.7"}
	if !ParseFilter(`\name_match\*server`).Match(RegionAll, Endpoint{}, info) {
		t.Error("name_match is case-sensitive")
	}
	if !ParseFilter(`\name_match\MY*`).Match(RegionAll, Endpoint{}, info) {
		t.Error("name_match pattern is case-sensitive")
	}
}

func TestFilterLimits(t *testing.T) {
	info := ServerInfo{Map: "de_dust", Region: RegionAll}
	// 64 conditions that hold, then one that fails: the 65th is ignored.
	f := strings.Repeat(`\map\de_dust`, 64) + `\map\other`
	if !ParseFilter(f).Match(RegionAll, Endpoint{}, info) {
		t.Error("65th condition was applied")
	}
	if ParseFilter(strings.Repeat(`\map\de_dust`, 63)+`\map\other`).Match(RegionAll, Endpoint{}, info) {
		t.Error("64th condition was ignored")
	}
	if n := len(ParseFilter(strings.Repeat(`\secure\1`, 1000)).conds); n != 64 {
		t.Errorf("kept %d conditions", n)
	}
	// d nested nor groups around a condition that holds.
	nest := func(d int) string { return strings.Repeat(`\nor\99`, d) + `\map\de_dust` }
	// nor applied 8 times to a true condition gives true, 7 times false.
	if !ParseFilter(nest(8)).Match(RegionAll, Endpoint{}, info) {
		t.Error("depth 8 not applied")
	}
	if ParseFilter(nest(7)).Match(RegionAll, Endpoint{}, info) {
		t.Error("depth 7 not applied")
	}
	// A ninth level is cut off with the rest of the string: the eighth group
	// is left empty and holds, so the seven around it give false.
	if ParseFilter(nest(9)).Match(RegionAll, Endpoint{}, info) {
		t.Error("depth 9 group was applied")
	}
	if got := depthOf(ParseFilter(nest(100)).conds); got != 8 {
		t.Errorf("depth = %d", got)
	}
	// Groups count toward the 64 conditions.
	if n := countConds(ParseFilter(strings.Repeat(`\nor\0`, 100)).conds); n != 64 {
		t.Errorf("kept %d groups", n)
	}
}

func depthOf(cs []condition) int {
	d := 0
	for _, c := range cs {
		if c.kind == condNor || c.kind == condNand {
			if x := 1 + depthOf(c.group); x > d {
				d = x
			}
		}
	}
	return d
}

func countConds(cs []condition) int {
	n := len(cs)
	for _, c := range cs {
		n += countConds(c.group)
	}
	return n
}

func TestCollapseAddr(t *testing.T) {
	tests := []struct {
		f    string
		want bool
	}{
		{`\collapse_addr_hash\1`, true},
		{`\gamedir\tf\collapse_addr_hash\1`, true},
		{`\collapse_addr_hash\0`, false},
		{`\nor\1\collapse_addr_hash\1`, false},
		{``, false},
	}
	for _, tt := range tests {
		if got := ParseFilter(tt.f).CollapseAddr(); got != tt.want {
			t.Errorf("CollapseAddr(%q) = %v", tt.f, got)
		}
	}
}
