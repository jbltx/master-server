package valve

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Endpoint is an IPv4 address and UDP port. It is comparable and usable as a map key.
type Endpoint struct {
	IP   [4]byte
	Port uint16
}

// ParseEndpoint parses an IPv4 "ip:port" string.
func ParseEndpoint(s string) (Endpoint, error) {
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return Endpoint{}, fmt.Errorf("valve: invalid endpoint %q: %w", s, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || strings.Contains(host, ":") {
		return Endpoint{}, fmt.Errorf("valve: invalid IP in endpoint %q", s)
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return Endpoint{}, fmt.Errorf("valve: endpoint %q is not IPv4", s)
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return Endpoint{}, fmt.Errorf("valve: invalid port in endpoint %q", s)
	}
	var e Endpoint
	copy(e.IP[:], ip4)
	e.Port = uint16(port)
	return e, nil
}

// EndpointFromUDPAddr converts a UDP address to an Endpoint. It accepts both
// 4-byte and 16-byte IPv4 forms and fails for nil or IPv6 addresses.
func EndpointFromUDPAddr(addr *net.UDPAddr) (Endpoint, error) {
	if addr == nil {
		return Endpoint{}, errors.New("valve: nil UDP address")
	}
	ip4 := addr.IP.To4()
	if ip4 == nil {
		return Endpoint{}, fmt.Errorf("valve: address %v is not IPv4", addr)
	}
	if addr.Port < 0 || addr.Port > 0xFFFF {
		return Endpoint{}, fmt.Errorf("valve: port %d out of range", addr.Port)
	}
	var e Endpoint
	copy(e.IP[:], ip4)
	e.Port = uint16(addr.Port)
	return e, nil
}

// EndpointFromKey is the inverse of Endpoint.Key. The top 16 bits of key are ignored.
func EndpointFromKey(key uint64) Endpoint {
	var e Endpoint
	binary.BigEndian.PutUint32(e.IP[:], uint32(key>>16))
	e.Port = uint16(key)
	return e
}

// String returns the endpoint as "ip:port".
func (e Endpoint) String() string {
	return net.IP(e.IP[:]).String() + ":" + strconv.Itoa(int(e.Port))
}

// IsZero reports whether e is 0.0.0.0:0.
func (e Endpoint) IsZero() bool { return e == Endpoint{} }

// Key returns ip<<16 | port. Keys are unique per endpoint and sort by IP then port.
func (e Endpoint) Key() uint64 {
	return uint64(binary.BigEndian.Uint32(e.IP[:]))<<16 | uint64(e.Port)
}

// Bytes returns the 6-byte wire form: the IPv4 address then the big-endian port.
func (e Endpoint) Bytes() []byte {
	b := make([]byte, 6)
	copy(b, e.IP[:])
	binary.BigEndian.PutUint16(b[4:], e.Port)
	return b
}

// UDPAddr returns e as a new *net.UDPAddr.
func (e Endpoint) UDPAddr() *net.UDPAddr {
	return &net.UDPAddr{IP: net.IPv4(e.IP[0], e.IP[1], e.IP[2], e.IP[3]).To4(), Port: int(e.Port)}
}
