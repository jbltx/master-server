package valve

import "strings"

// Filter is a parsed server list filter string.
type Filter struct {
	gameDir string
	mapName string
	secure  bool
	linux   bool
	empty   bool
	full    bool
}

// ParseFilter parses a backslash key/value filter string. It never fails.
// Supported keys are gamedir, map, secure, linux, empty and full; the last
// four apply only when their value is "1". Unknown keys are skipped.
func ParseFilter(s string) Filter {
	var f Filter
	splitPairs(s, func(k, v string) {
		switch k {
		case "gamedir":
			f.gameDir = v
		case "map":
			f.mapName = v
		case "secure":
			f.secure = v == "1"
		case "linux":
			f.linux = v == "1"
		case "empty":
			f.empty = v == "1"
		case "full":
			f.full = v == "1"
		}
	})
	return f
}

// Match reports whether a server described by info satisfies f for a list
// request made with region. RegionAll matches every server region. empty
// means "not empty" and full means "not full".
func (f Filter) Match(region Region, info ServerInfo) bool {
	if region != RegionAll && info.Region != region {
		return false
	}
	if f.gameDir != "" && !strings.EqualFold(f.gameDir, info.GameDir) {
		return false
	}
	if f.mapName != "" && !strings.EqualFold(f.mapName, info.Map) {
		return false
	}
	if f.secure && !info.Secure {
		return false
	}
	if f.linux && info.OS != Linux {
		return false
	}
	if f.empty && info.Players <= 0 {
		return false
	}
	if f.full && info.Players >= info.Max {
		return false
	}
	return true
}
