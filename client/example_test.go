package client_test

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/jbltx/master-server/client"
	"github.com/jbltx/master-server/server"
	"github.com/jbltx/master-server/store"
	_ "github.com/jbltx/master-server/store/memory" // registers the "memory" driver
	"github.com/jbltx/master-server/valve"
)

// startMaster runs an in-process master server on a loopback port and
// returns its address and a function that stops it.
func startMaster() (string, func()) {
	st, err := store.Open(context.Background(), "memory", store.Options{
		HeartbeatExpiration: 10 * time.Minute,
		ChallengeExpiration: 30 * time.Second,
	})
	if err != nil {
		panic(err)
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		panic(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.New(st, server.WithLogger(slog.New(slog.DiscardHandler))).Serve(ctx, conn)
	}()
	return conn.LocalAddr().String(), func() {
		cancel()
		<-done
		_ = st.Close(context.Background())
	}
}

func ExampleClient_List() {
	addr, stop := startMaster()
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c, err := client.Dial(addr, client.WithTimeout(2*time.Second), client.WithRetries(2))
	if err != nil {
		fmt.Println(err)
		return
	}
	defer c.Close()

	// Register this socket as a game server, so the list is not empty. The
	// master handles packets from one sender in order, so the list request
	// below sees the registration.
	err = c.Register(ctx, valve.ServerInfo{GameDir: "cstrike", Map: "de_dust", Region: valve.RegionEurope})
	if err != nil {
		fmt.Println(err)
		return
	}

	servers, err := c.List(ctx, valve.RegionEurope, `\gamedir\cstrike`)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(len(servers), servers[0].String() == c.LocalAddr().String())

	none, err := c.List(ctx, valve.RegionAll, `\gamedir\valve`)
	fmt.Println(len(none), err)
	// Output:
	// 1 true
	// 0 <nil>
}

func ExampleClient_Register() {
	addr, stop := startMaster()
	defer stop()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c, err := client.Dial(addr)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer c.Close()

	info := valve.ServerInfo{Protocol: 48, GameDir: "valve", Map: "crossfire", Max: 16, OS: valve.Linux, Region: valve.RegionAll}

	// Register asks for a challenge, then sends the registration. The master
	// sends no acknowledgement. Call it again before the heartbeat expiration
	// to stay listed.
	if err := c.Register(ctx, info); err != nil {
		fmt.Println(err)
		return
	}
	servers, _ := c.List(ctx, valve.RegionAll, "")
	fmt.Println("listed:", len(servers))

	// Quit removes the server at once.
	if err := c.Quit(ctx); err != nil {
		fmt.Println(err)
		return
	}
	servers, _ = c.List(ctx, valve.RegionAll, "")
	fmt.Println("listed:", len(servers))
	// Output:
	// listed: 1
	// listed: 0
}
