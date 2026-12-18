// Package valve implements the wire format of Valve's legacy Master Server
// Query Protocol. It holds pure encoding and decoding functions only.
package valve

import "encoding/binary"

// Region identifies the part of the world a game server is located in.
type Region uint8

// Region codes used in list requests and registrations.
const (
	RegionUSEastCoast  Region = 0x00 // United States, east coast
	RegionUSWestCoast  Region = 0x01 // United States, west coast
	RegionSouthAmerica Region = 0x02 // South America
	RegionEurope       Region = 0x03 // Europe
	RegionAsia         Region = 0x04 // Asia
	RegionAustralia    Region = 0x05 // Australia
	RegionMiddleEast   Region = 0x06 // Middle East
	RegionAfrica       Region = 0x07 // Africa
	RegionAll          Region = 0xFF // Every region
)

// OperatingSystem identifies the platform a game server runs on.
type OperatingSystem string

// Operating system codes used in registrations.
const (
	Windows OperatingSystem = "w" // Microsoft Windows
	Linux   OperatingSystem = "l" // Linux
	OSX     OperatingSystem = "o" // macOS
)

// First bytes of the packets a master server receives.
const (
	// RequestServerListHeader starts a server list request.
	RequestServerListHeader byte = 0x31
	// RequestJoinHeader is a challenge request.
	RequestJoinHeader byte = 0x71
	// RequestQuitHeader starts a quit packet.
	RequestQuitHeader byte = 0x62
	// RequestChallengeHeader starts a registration packet.
	RequestChallengeHeader byte = 0x30
)

var (
	listResponseHeader      = []byte{0xFF, 0xFF, 0xFF, 0xFF, 0x66, 0x0A}
	challengeResponseHeader = []byte{0xFF, 0xFF, 0xFF, 0xFF, 0x73, 0x0A}
)

// challengeByteOrder is the byte order of the numbers in a challenge reply
// and in an Xash3D challenge request. The open-source implementations cited here
// all write them little-endian: FWGS/xash3d-master (put_u32_le in
// crates/xash3d-protocol/src/net/master.rs), FWGS/pymaster (pack('I', ...)
// and unpack('<I', ...) in pymaster.py) and anzz1/hlmaster (a native u32 on
// x86 in hlmaster.c).
var challengeByteOrder = binary.LittleEndian
