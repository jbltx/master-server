package valve_test

import (
	"fmt"

	"github.com/jbltx/master-server/valve"
)

// The first request of a listing: every region, the zero seed and a filter.
func ExampleListRequest_Marshal() {
	req := valve.ListRequest{Region: valve.RegionAll, Filter: `\gamedir\cstrike`}
	fmt.Printf("% X\n", req.Marshal())
	// Output:
	// 31 FF 30 2E 30 2E 30 2E 30 3A 30 00 5C 67 61 6D 65 64 69 72 5C 63 73 74 72 69 6B 65 00
}

func ExampleParseListResponse() {
	a, _ := valve.ParseEndpoint("1.2.3.4:27015")
	b, _ := valve.ParseEndpoint("5.6.7.8:27016")
	packet := valve.MarshalListResponse([]valve.Endpoint{a, b}, true)
	fmt.Printf("% X\n", packet)

	endpoints, final, err := valve.ParseListResponse(packet)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(endpoints, final)
	// Output:
	// FF FF FF FF 66 0A 01 02 03 04 69 87 05 06 07 08 69 88 00 00 00 00 00 00
	// [1.2.3.4:27015 5.6.7.8:27016] true
}

func ExampleMarshalChallengeResponse() {
	packet := valve.MarshalChallengeResponse(0x12345678)
	fmt.Printf("% X\n", packet)

	challenge, err := valve.ParseChallengeResponse(packet)
	fmt.Printf("%#x %v\n", challenge, err)
	// Output:
	// FF FF FF FF 73 0A 78 56 34 12
	// 0x12345678 <nil>
}

func ExampleMarshalChallengeResponseEcho() {
	req, _ := valve.ParseChallengeRequest([]byte("q\xff\x21\x43\x65\x87"))
	fmt.Printf("%v %#x\n", req.HasEcho, req.Echo)

	packet := valve.MarshalChallengeResponseEcho(0x12345678, req.Echo)
	fmt.Printf("% X\n", packet)
	// Output:
	// true 0x87654321
	// FF FF FF FF 73 0A 78 56 34 12 21 43 65 87
}

func ExampleParseRegistration() {
	packet := []byte("0\n\\protocol\\48\\challenge\\4161802725\\players\\0\\max\\32\\bots\\3" +
		"\\gamedir\\valve\\map\\rats_bathroom\\os\\l\\region\\255\\product\\valve\n")
	info, err := valve.ParseRegistration(packet)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(info.Protocol, info.Challenge, uint32(info.Challenge))
	fmt.Println(info.GameDir, info.Map, info.Max, info.Bots, info.OS, info.Region == valve.RegionAll)
	// Output:
	// 48 -133164571 4161802725
	// valve rats_bathroom 32 3 l true
}

func ExampleParseFilter() {
	f := valve.ParseFilter(`\gamedir\cstrike\secure\1\nor\1\map\de_dust`)
	ep, _ := valve.ParseEndpoint("1.2.3.4:27015")

	aztec := valve.ServerInfo{GameDir: "cstrike", Map: "de_aztec", Secure: true, Region: valve.RegionEurope}
	dust := valve.ServerInfo{GameDir: "cstrike", Map: "de_dust", Secure: true, Region: valve.RegionEurope}

	fmt.Println(f.Match(valve.RegionAll, ep, aztec))
	fmt.Println(f.Match(valve.RegionAll, ep, dust))
	fmt.Println(f.Match(valve.RegionAsia, ep, aztec))
	// Output:
	// true
	// false
	// false
}

// The next page: the seed is the last address of the previous reply.
func ExampleListRequest_Marshal_nextPage() {
	seed, _ := valve.ParseEndpoint("1.2.3.4:27015")
	req := valve.ListRequest{Region: valve.RegionEurope, Seed: seed}
	fmt.Printf("% X\n", req.Marshal())
	fmt.Printf("%q\n", req.Marshal())
	// Output:
	// 31 03 31 2E 32 2E 33 2E 34 3A 32 37 30 31 35 00 00
	// "1\x031.2.3.4:27015\x00\x00"
}

// A full final page of 231 servers fits in 1400 bytes.
func ExampleMarshalListResponse() {
	page := make([]valve.Endpoint, 231)
	for i := range page {
		page[i] = valve.Endpoint{IP: [4]byte{10, 0, 0, byte(i + 1)}, Port: 27015}
	}
	fmt.Println(len(valve.MarshalListResponse(page, true)))
	fmt.Println(len(valve.MarshalListResponse(page, false)))
	// Output:
	// 1398
	// 1392
}

func ExampleMarshalChallengeRequest() {
	fmt.Printf("% X\n", valve.MarshalChallengeRequest())
	fmt.Printf("% X\n", valve.ChallengeRequest{HasEcho: true, Echo: 0x87654321}.Marshal())
	// Output:
	// 71
	// 71 FF 21 43 65 87
}

func ExampleServerInfo_MarshalRegistration() {
	info := valve.ServerInfo{Protocol: 48, Challenge: 12345, Max: 16, GameDir: "valve", Map: "crossfire",
		OS: valve.Linux, Region: valve.RegionEurope, Type: "d", Version: "1.0", Product: "valve"}
	fmt.Printf("%q\n", info.MarshalRegistration())
	// Output:
	// "0\n\\protocol\\48\\challenge\\12345\\players\\0\\max\\16\\bots\\0\\gamedir\\valve\\map\\crossfire\\password\\0\\os\\l\\lan\\0\\region\\3\\type\\d\\secure\\0\\version\\1.0\\product\\valve\n"
}

func ExampleMarshalQuit() {
	fmt.Printf("% X\n", valve.MarshalQuit())
	fmt.Println(valve.IsQuit([]byte{0x62, 0x0A, 0x00}))
	// Output:
	// 62 0A
	// true
}
