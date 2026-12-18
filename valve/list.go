package valve

import (
	"bytes"
	"errors"
	"fmt"
)

// ListRequest is a server list request sent by a client to a master server.
type ListRequest struct {
	Region Region
	Seed   Endpoint // last address received, or the zero endpoint for the first request
	Filter string
}

// Marshal encodes r as a datagram.
func (r ListRequest) Marshal() []byte {
	b := []byte{RequestServerListHeader, byte(r.Region)}
	b = append(b, r.Seed.String()...)
	b = append(b, 0)
	b = append(b, r.Filter...)
	return append(b, 0)
}

// ParseListRequest decodes a whole server list request datagram, including
// its leading 0x31 byte. A missing final terminator or filter is accepted,
// and an empty seed means the zero endpoint.
func ParseListRequest(packet []byte) (ListRequest, error) {
	if len(packet) < 2 {
		return ListRequest{}, errors.New("valve: list request too short")
	}
	if packet[0] != RequestServerListHeader {
		return ListRequest{}, fmt.Errorf("valve: list request starts with 0x%02X", packet[0])
	}
	r := ListRequest{Region: Region(packet[1])}
	rest := packet[2:]
	seed, rest, _ := bytes.Cut(rest, []byte{0})
	if len(seed) > 0 {
		e, err := ParseEndpoint(string(seed))
		if err != nil {
			return ListRequest{}, err
		}
		r.Seed = e
	}
	filter, _, _ := bytes.Cut(rest, []byte{0})
	r.Filter = string(filter)
	return r, nil
}

// MarshalListResponse encodes a server list reply. When final is true the
// 0.0.0.0:0 end-of-list entry is appended.
func MarshalListResponse(endpoints []Endpoint, final bool) []byte {
	n := len(endpoints)
	if final {
		n++
	}
	b := make([]byte, 0, len(listResponseHeader)+6*n)
	b = append(b, listResponseHeader...)
	for _, e := range endpoints {
		b = append(b, e.Bytes()...)
	}
	if final {
		b = append(b, make([]byte, 6)...)
	}
	return b
}

// ParseListResponse decodes a server list reply. final is true when the
// 0.0.0.0:0 entry is found; that entry is not returned and ends parsing.
func ParseListResponse(packet []byte) (endpoints []Endpoint, final bool, err error) {
	if !bytes.HasPrefix(packet, listResponseHeader) {
		return nil, false, errors.New("valve: invalid list response header")
	}
	body := packet[len(listResponseHeader):]
	if len(body)%6 != 0 {
		return nil, false, fmt.Errorf("valve: list response body of %d bytes is not a multiple of 6", len(body))
	}
	for ; len(body) > 0; body = body[6:] {
		var e Endpoint
		copy(e.IP[:], body[:4])
		e.Port = uint16(body[4])<<8 | uint16(body[5])
		if e.IsZero() {
			return endpoints, true, nil
		}
		endpoints = append(endpoints, e)
	}
	return endpoints, false, nil
}
