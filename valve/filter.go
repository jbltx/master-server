package valve

import (
	"net"
	"strconv"
	"strings"
)

// Limits on a parsed filter. The filter string comes from the network, so
// the rest of the string is ignored once either limit is reached.
const (
	maxFilterConditions = 64
	maxFilterDepth      = 8
)

type condKind uint8

const (
	condDedicated condKind = iota
	condProxy
	condSecure
	condLinux
	condPassword
	condNoPassword
	condNotEmpty
	condNotFull
	condNoPlayers
	condWhite
	condGameDir
	condMap
	condAppID
	condNotAppID
	condGameType
	condGameData
	condGameDataOr
	condNameMatch
	condVersionMatch
	condGameAddr
	condFalse // a condition whose value was invalid
	condNor
	condNand
)

type condition struct {
	kind    condKind
	text    string   // gamedir, map, or a lower-cased pattern
	tags    []string // lower-cased tags
	num     int32    // appid
	ip      [4]byte  // gameaddr
	port    uint16   // gameaddr
	hasPort bool     // gameaddr
	group   []condition
}

// Filter is a parsed server list filter: a list of conditions that must all
// hold, where nor and nand conditions hold a nested list.
type Filter struct {
	conds    []condition
	collapse bool
}

type filterPair struct{ key, value string }

// ParseFilter parses a backslash key/value filter string. It never fails:
// unknown keys are skipped with their value, boolean keys with an unexpected
// value add no condition, and invalid values add a condition that is always
// false. At most 64 conditions are kept and groups nest at most 8 deep; the
// rest of the string is ignored beyond either limit.
func ParseFilter(s string) Filter {
	var pairs []filterPair
	splitPairs(s, func(k, v string) { pairs = append(pairs, filterPair{k, v}) })
	p := filterParser{pairs: pairs}
	var f Filter
	f.conds = p.list(len(pairs), 0, &f)
	return f
}

type filterParser struct {
	pairs []filterPair
	pos   int
	count int
	stop  bool
}

// list parses the next n pairs at the given depth. f is non-nil at top level
// only, where collapse_addr_hash is honoured.
func (p *filterParser) list(n, depth int, f *Filter) []condition {
	var out []condition
	end := p.pos + n
	for p.pos < end && !p.stop {
		pr := p.pairs[p.pos]
		p.pos++
		if pr.key == "nor" || pr.key == "nand" {
			remaining := end - p.pos
			k, err := strconv.Atoi(pr.value)
			if err != nil || k < 0 || k > remaining {
				k = remaining
			}
			if depth+1 > maxFilterDepth || p.count >= maxFilterConditions {
				p.stop = true
				break
			}
			p.count++
			kind := condNor
			if pr.key == "nand" {
				kind = condNand
			}
			out = append(out, condition{kind: kind, group: p.list(k, depth+1, nil)})
			continue
		}
		if pr.key == "collapse_addr_hash" {
			if f != nil && pr.value == "1" {
				f.collapse = true
			}
			continue
		}
		c, ok := parseCondition(pr.key, pr.value)
		if !ok {
			continue
		}
		if p.count >= maxFilterConditions {
			p.stop = true
			break
		}
		p.count++
		out = append(out, c)
	}
	if p.stop {
		p.pos = len(p.pairs)
	} else {
		p.pos = end
	}
	return out
}

func parseCondition(k, v string) (condition, bool) {
	flag := func(kind condKind) (condition, bool) { return condition{kind: kind}, v == "1" }
	switch k {
	case "dedicated":
		return flag(condDedicated)
	case "proxy":
		return flag(condProxy)
	case "secure":
		return flag(condSecure)
	case "linux":
		return flag(condLinux)
	case "empty":
		return flag(condNotEmpty)
	case "full":
		return flag(condNotFull)
	case "noplayers":
		return flag(condNoPlayers)
	case "white":
		return flag(condWhite)
	case "password":
		switch v {
		case "0":
			return condition{kind: condNoPassword}, true
		case "1":
			return condition{kind: condPassword}, true
		}
		return condition{}, false
	case "gamedir":
		return condition{kind: condGameDir, text: v}, true
	case "map":
		return condition{kind: condMap, text: v}, true
	case "appid", "napp", "nappid":
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return condition{kind: condFalse}, true
		}
		kind := condAppID
		if k != "appid" {
			kind = condNotAppID
		}
		return condition{kind: kind, num: int32(n)}, true
	case "gametype":
		return condition{kind: condGameType, tags: splitTags(v)}, true
	case "gamedata":
		return condition{kind: condGameData, tags: splitTags(v)}, true
	case "gamedataor":
		return condition{kind: condGameDataOr, tags: splitTags(v)}, true
	case "name_match":
		return condition{kind: condNameMatch, text: strings.ToLower(v)}, true
	case "version_match":
		return condition{kind: condVersionMatch, text: strings.ToLower(v)}, true
	case "gameaddr":
		c := condition{kind: condGameAddr}
		host := v
		if strings.Contains(v, ":") {
			ep, err := ParseEndpoint(v)
			if err != nil {
				return condition{kind: condFalse}, true
			}
			c.ip, c.port, c.hasPort = ep.IP, ep.Port, true
			return c, true
		}
		ip := net.ParseIP(host).To4()
		if ip == nil {
			return condition{kind: condFalse}, true
		}
		copy(c.ip[:], ip)
		return c, true
	}
	return condition{}, false
}

// splitTags splits a comma-separated list into lower-cased, trimmed,
// non-empty tags.
func splitTags(s string) []string {
	var out []string
	for _, t := range strings.Split(s, ",") {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// CollapseAddr reports whether the filter holds collapse_addr_hash\1 at top
// level, asking for one server per IP address.
func (f Filter) CollapseAddr() bool { return f.collapse }

// Match reports whether a server at ep described by info satisfies f for a
// list request made with region. RegionAll matches every server region.
func (f Filter) Match(region Region, ep Endpoint, info ServerInfo) bool {
	if region != RegionAll && info.Region != region {
		return false
	}
	m := matcher{ep: ep, info: &info}
	return m.all(f.conds)
}

type matcher struct {
	ep       Endpoint
	info     *ServerInfo
	tags     map[string]struct{}
	gameData map[string]struct{}
	parsed   bool
}

func (m *matcher) all(cs []condition) bool {
	for i := range cs {
		if !m.one(&cs[i]) {
			return false
		}
	}
	return true
}

func (m *matcher) any(cs []condition) bool {
	for i := range cs {
		if m.one(&cs[i]) {
			return true
		}
	}
	return false
}

func (m *matcher) one(c *condition) bool {
	info := m.info
	switch c.kind {
	case condDedicated:
		return strings.EqualFold(info.Type, "d")
	case condProxy:
		return strings.EqualFold(info.Type, "p")
	case condSecure:
		return info.Secure
	case condLinux:
		return info.OS == Linux
	case condPassword:
		return info.Password
	case condNoPassword:
		return !info.Password
	case condNotEmpty:
		return info.Players > 0
	case condNotFull:
		return info.Players < info.Max
	case condNoPlayers:
		return info.Players == 0
	case condWhite, condFalse:
		return false
	case condGameDir:
		return strings.EqualFold(c.text, info.GameDir)
	case condMap:
		return strings.EqualFold(c.text, info.Map)
	case condAppID:
		return info.AppID != 0 && info.AppID == c.num
	case condNotAppID:
		return info.AppID != c.num
	case condGameType:
		m.parse()
		return len(m.tags) > 0 && containsAll(m.tags, c.tags)
	case condGameData:
		m.parse()
		return len(m.gameData) > 0 && containsAll(m.gameData, c.tags)
	case condGameDataOr:
		m.parse()
		return containsAny(m.gameData, c.tags)
	case condNameMatch:
		return info.Name != "" && matchPattern(c.text, strings.ToLower(info.Name))
	case condVersionMatch:
		return info.Version != "" && matchPattern(c.text, strings.ToLower(info.Version))
	case condGameAddr:
		return m.ep.IP == c.ip && (!c.hasPort || m.ep.Port == c.port)
	case condNor:
		return !m.any(c.group)
	case condNand:
		return len(c.group) == 0 || !m.all(c.group)
	}
	return false
}

func (m *matcher) parse() {
	if !m.parsed {
		m.tags = tagSet(m.info.Tags)
		m.gameData = tagSet(m.info.GameData)
		m.parsed = true
	}
}

func tagSet(s string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, t := range splitTags(s) {
		set[t] = struct{}{}
	}
	return set
}

func containsAll(have map[string]struct{}, want []string) bool {
	for _, w := range want {
		if _, ok := have[w]; !ok {
			return false
		}
	}
	return true
}

func containsAny(have map[string]struct{}, want []string) bool {
	for _, w := range want {
		if _, ok := have[w]; ok {
			return true
		}
	}
	return false
}

// matchPattern reports whether s matches pattern p in full, where '*' matches
// any run of characters and every other byte is literal. Both are expected
// lower-cased. Each literal segment is matched at its leftmost position, which
// is correct when '*' is the only wildcard.
func matchPattern(p, s string) bool {
	segs := strings.Split(p, "*")
	if len(segs) == 1 {
		return p == s
	}
	first, last := segs[0], segs[len(segs)-1]
	if !strings.HasPrefix(s, first) {
		return false
	}
	s = s[len(first):]
	for _, seg := range segs[1 : len(segs)-1] {
		i := strings.Index(s, seg)
		if i < 0 {
			return false
		}
		s = s[i+len(seg):]
	}
	return strings.HasSuffix(s, last)
}
