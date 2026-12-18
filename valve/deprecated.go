package valve

import (
	"bytes"
	"errors"
)

// ServerListHeader is the header of a server list reply.
//
// Deprecated: removed once server/ is ported.
var ServerListHeader = []byte{0xFF, 0xFF, 0xFF, 0xFF, 0x66, 0x0A}

// ChallengeHeader is the header of a challenge reply.
//
// Deprecated: removed once server/ is ported.
var ChallengeHeader = []byte{0xFF, 0xFF, 0xFF, 0xFF, 0x73, 0x0A}

// QuitHeader is the quit packet with a trailing zero byte.
//
// Deprecated: removed once server/ is ported.
var QuitHeader = []byte{0x62, 0x0A, 0x00}

// ChallengeRequest holds the fields of a registration packet.
//
// Deprecated: removed once server/ is ported.
type ChallengeRequest struct {
	Protocol       int32           `challenge:"protocol"`
	ChallengeValue int32           `challenge:"challenge"`
	Players        int32           `challenge:"players"`
	Max            int32           `challenge:"max"`
	Bots           bool            `challenge:"bots"`
	GameDir        string          `challenge:"gamedir"`
	Map            string          `challenge:"map"`
	Password       bool            `challenge:"password"`
	OS             OperatingSystem `challenge:"os"`
	Lan            bool            `challenge:"lan"`
	Region         Region          `challenge:"region"`
	Type           string          `challenge:"type"`
	Secure         bool            `challenge:"secure"`
	Version        string          `challenge:"version"`
	Product        string          `challenge:"product"`
}

// UnmarshallChallenge fills ret, a *ChallengeRequest, from the key/value text
// of a registration packet without its leading 0x30 byte.
//
// Deprecated: removed once server/ is ported.
func UnmarshallChallenge(message []byte, ret interface{}) error {
	r, ok := ret.(*ChallengeRequest)
	if !ok || r == nil {
		return errors.New("valve: UnmarshallChallenge needs a *ChallengeRequest")
	}
	packet := append([]byte{RequestChallengeHeader, 0x0A}, bytes.TrimLeft(message, "\n")...)
	info, err := ParseRegistration(packet)
	if err != nil {
		return err
	}
	*r = ChallengeRequest{
		Protocol: info.Protocol, ChallengeValue: info.Challenge, Players: info.Players,
		Max: info.Max, Bots: info.Bots != 0, GameDir: info.GameDir, Map: info.Map,
		Password: info.Password, OS: info.OS, Lan: info.Lan, Region: info.Region,
		Type: info.Type, Secure: info.Secure, Version: info.Version, Product: info.Product,
	}
	return nil
}
