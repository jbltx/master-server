package valve

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// MarshalChallengeRequest returns the plain challenge request: the single
// byte 0x71 ('q'). Masters written for Valve's servers (anzz1/hlmaster,
// wtrsltnk/hlmaster) dispatch on this first byte alone.
func MarshalChallengeRequest() []byte { return []byte{RequestJoinHeader} }

// ChallengeRequest is a decoded challenge request. Xash3D FWGS servers send
// 'q' 0xFF followed by a little-endian number of their own, which the master
// must echo back after its challenge; older Xash engines send 'q' 0xFF alone.
// A bare 'q' is the plain request, the form that masters written for Valve's
// servers (anzz1/hlmaster, wtrsltnk/hlmaster) dispatch on.
type ChallengeRequest struct {
	// HasEcho reports whether the request carried a number to echo.
	HasEcho bool
	// Echo is the number to send back in the challenge reply.
	Echo uint32
}

// ParseChallengeRequest decodes a challenge request. The first byte must be
// 'q'. A packet of at least 6 bytes whose second byte is 0xFF carries an echo
// number in bytes 2 to 5, little-endian; any other packet starting with 'q'
// is a plain request.
func ParseChallengeRequest(packet []byte) (ChallengeRequest, error) {
	if len(packet) == 0 || packet[0] != RequestJoinHeader {
		return ChallengeRequest{}, errors.New("valve: invalid challenge request header")
	}
	if len(packet) >= 6 && packet[1] == 0xFF {
		return ChallengeRequest{HasEcho: true, Echo: challengeByteOrder.Uint32(packet[2:6])}, nil
	}
	return ChallengeRequest{}, nil
}

// Marshal encodes r: the bare 'q' without an echo number, or 'q' 0xFF and the
// little-endian echo number with one.
func (r ChallengeRequest) Marshal() []byte {
	if !r.HasEcho {
		return MarshalChallengeRequest()
	}
	b := []byte{RequestJoinHeader, 0xFF, 0, 0, 0, 0}
	challengeByteOrder.PutUint32(b[2:], r.Echo)
	return b
}

// MarshalChallengeResponse encodes the 10-byte challenge reply carrying challenge.
func MarshalChallengeResponse(challenge int32) []byte {
	b := make([]byte, len(challengeResponseHeader)+4)
	copy(b, challengeResponseHeader)
	challengeByteOrder.PutUint32(b[len(challengeResponseHeader):], uint32(challenge))
	return b
}

// MarshalChallengeResponseEcho encodes the 14-byte challenge reply that
// Xash3D FWGS servers expect: the master's challenge followed by the number
// the server sent in its request, both little-endian.
func MarshalChallengeResponseEcho(challenge int32, echo uint32) []byte {
	b := make([]byte, len(challengeResponseHeader)+8)
	copy(b, challengeResponseHeader)
	challengeByteOrder.PutUint32(b[len(challengeResponseHeader):], uint32(challenge))
	challengeByteOrder.PutUint32(b[len(challengeResponseHeader)+4:], echo)
	return b
}

// ParseChallengeResponse decodes a challenge reply of either form and returns
// its challenge number.
func ParseChallengeResponse(packet []byte) (int32, error) {
	c, _, _, err := ParseChallengeResponseEcho(packet)
	return c, err
}

// ParseChallengeResponseEcho decodes a challenge reply. The body is 4 bytes
// (challenge only) or 8 bytes (challenge then echo number); hasEcho reports
// which.
func ParseChallengeResponseEcho(packet []byte) (challenge int32, echo uint32, hasEcho bool, err error) {
	if !bytes.HasPrefix(packet, challengeResponseHeader) {
		return 0, 0, false, errors.New("valve: invalid challenge response header")
	}
	body := packet[len(challengeResponseHeader):]
	switch len(body) {
	case 4:
		return int32(challengeByteOrder.Uint32(body)), 0, false, nil
	case 8:
		return int32(challengeByteOrder.Uint32(body)), challengeByteOrder.Uint32(body[4:]), true, nil
	}
	return 0, 0, false, fmt.Errorf("valve: challenge response body is %d bytes, want 4 or 8", len(body))
}

// ServerInfo is the content of a registration packet sent by a game server.
type ServerInfo struct {
	Protocol  int32
	Challenge int32
	Players   int32
	Max       int32
	Bots      int32
	GameDir   string
	Map       string
	Password  bool
	OS        OperatingSystem
	Lan       bool
	Region    Region
	Type      string
	Secure    bool
	Version   string
	Product   string
	// AppID is the Steam application id (key appid). None of the cited
	// open-source projects sends it; it is accepted so that the appid and napp filters can work for
	// servers that do.
	AppID int32
	// Tags is the raw comma-separated tag list (key gametype) that the
	// gametype filter matches against. It is accepted when a server sends it.
	Tags string
	// GameData is a raw comma-separated tag list (key gamedata). None of the
	// cited open-source projects sends it; it is accepted so that the gamedata and gamedataor
	// filters can work for servers that do.
	GameData string
	// Name is the server name (key name). None of the cited open-source
	// projects sends it; it is accepted so that the name_match filter can work for servers that do.
	Name string
}

var registrationPrefix = []byte{RequestChallengeHeader, 0x0A}

// splitPairs splits backslash-delimited "\k\v\k\v" text into key/value pairs.
// A trailing key without a value gets an empty value.
func splitPairs(s string, fn func(key, value string)) {
	s = strings.TrimPrefix(s, `\`)
	if s == "" {
		return
	}
	parts := strings.Split(s, `\`)
	for i := 0; i < len(parts); i += 2 {
		v := ""
		if i+1 < len(parts) {
			v = parts[i+1]
		}
		fn(parts[i], v)
	}
}

// ParseRegistration decodes a whole registration datagram, including its
// leading 0x30 0x0A bytes. Only the challenge key is required. Missing keys
// keep their zero value, except Region which defaults to RegionAll. Unknown
// keys are ignored. Booleans are true only for "1". The challenge value may
// be signed or unsigned 32-bit decimal; values above MaxInt32 are stored as
// their int32 bit pattern. The os value is stored in lower case. Trailing newlines and
// zero bytes are ignored.
func ParseRegistration(packet []byte) (ServerInfo, error) {
	if !bytes.HasPrefix(packet, registrationPrefix) {
		return ServerInfo{}, errors.New("valve: invalid registration header")
	}
	text := strings.TrimRight(string(packet[len(registrationPrefix):]), "\n\x00")
	info := ServerInfo{Region: RegionAll}
	var err error
	haveChallenge := false
	setInt := func(dst *int32, key, v string) {
		if err != nil {
			return
		}
		n, e := strconv.ParseInt(v, 10, 32)
		if e != nil {
			err = fmt.Errorf("valve: registration key %q has invalid integer %q", key, v)
			return
		}
		*dst = int32(n)
	}
	splitPairs(text, func(k, v string) {
		switch k {
		case "protocol":
			setInt(&info.Protocol, k, v)
		case "challenge":
			haveChallenge = true
			if err != nil {
				return
			}
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil || n < math.MinInt32 || n > math.MaxUint32 {
				err = fmt.Errorf("valve: registration key %q has invalid integer %q", k, v)
				return
			}
			info.Challenge = int32(uint32(n))
		case "players":
			setInt(&info.Players, k, v)
		case "max":
			setInt(&info.Max, k, v)
		case "bots":
			setInt(&info.Bots, k, v)
		case "gamedir":
			info.GameDir = v
		case "map":
			info.Map = v
		case "password":
			info.Password = v == "1"
		case "os":
			info.OS = OperatingSystem(strings.ToLower(v))
		case "lan":
			info.Lan = v == "1"
		case "region":
			if err == nil {
				n, e := strconv.ParseUint(v, 10, 8)
				if e != nil {
					err = fmt.Errorf("valve: registration key %q has invalid integer %q", k, v)
					return
				}
				info.Region = Region(n)
			}
		case "type":
			info.Type = v
		case "secure":
			info.Secure = v == "1"
		case "version":
			info.Version = v
		case "product":
			info.Product = v
		case "appid":
			setInt(&info.AppID, k, v)
		case "gametype":
			info.Tags = v
		case "gamedata":
			info.GameData = v
		case "name":
			info.Name = v
		}
	})
	if err != nil {
		return ServerInfo{}, err
	}
	if !haveChallenge {
		return ServerInfo{}, errors.New("valve: registration has no challenge key")
	}
	return info, nil
}

func boolString(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// MarshalRegistration encodes s as a registration datagram with every
// standard key, followed by appid, gametype, gamedata and name when they are
// non-zero. String values must not contain backslashes.
func (s ServerInfo) MarshalRegistration() []byte {
	var b strings.Builder
	b.Write(registrationPrefix)
	kv := func(k, v string) { b.WriteString(`\` + k + `\` + v) }
	itoa := func(n int32) string { return strconv.FormatInt(int64(n), 10) }
	kv("protocol", itoa(s.Protocol))
	kv("challenge", itoa(s.Challenge))
	kv("players", itoa(s.Players))
	kv("max", itoa(s.Max))
	kv("bots", itoa(s.Bots))
	kv("gamedir", s.GameDir)
	kv("map", s.Map)
	kv("password", boolString(s.Password))
	kv("os", string(s.OS))
	kv("lan", boolString(s.Lan))
	kv("region", strconv.Itoa(int(s.Region)))
	kv("type", s.Type)
	kv("secure", boolString(s.Secure))
	kv("version", s.Version)
	kv("product", s.Product)
	if s.AppID != 0 {
		kv("appid", itoa(s.AppID))
	}
	if s.Tags != "" {
		kv("gametype", s.Tags)
	}
	if s.GameData != "" {
		kv("gamedata", s.GameData)
	}
	if s.Name != "" {
		kv("name", s.Name)
	}
	b.WriteByte(0x0A)
	return []byte(b.String())
}

// MarshalQuit returns the quit packet 62 0A.
func MarshalQuit() []byte { return []byte{RequestQuitHeader, 0x0A} }

// IsQuit reports whether packet is exactly 62 0A or 62 0A 00.
func IsQuit(packet []byte) bool {
	switch len(packet) {
	case 2:
		return packet[0] == RequestQuitHeader && packet[1] == 0x0A
	case 3:
		return packet[0] == RequestQuitHeader && packet[1] == 0x0A && packet[2] == 0
	}
	return false
}
