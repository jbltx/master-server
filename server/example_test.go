package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http/httptest"
	"time"

	"github.com/jbltx/master-server/client"
	"github.com/jbltx/master-server/server"
	"github.com/jbltx/master-server/status"
	"github.com/jbltx/master-server/store"
	_ "github.com/jbltx/master-server/store/memory" // registers the "memory" driver
	"github.com/jbltx/master-server/valve"
)

func ExampleServer() {
	ctx := context.Background()

	// Open a store. The caller owns it and closes it.
	st, err := store.Open(ctx, "memory", store.Options{
		HeartbeatExpiration: 10 * time.Minute,
		ChallengeExpiration: 30 * time.Second,
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer st.Close(ctx)

	srv := server.New(st,
		server.WithLogger(slog.New(slog.DiscardHandler)),
		server.WithPageSize(100),
		server.WithRateLimit(20, 100),
		server.WithGlobalRateLimit(10000),
		server.WithWorkers(4),
		server.WithRequestTimeout(2*time.Second),
	)

	// Serve on a socket of your own; ListenAndServe(ctx, ":27010") binds one for you.
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		fmt.Println(err)
		return
	}
	serveCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(serveCtx, conn) }()

	// Register a game server and list it through the client package.
	c, err := client.Dial(conn.LocalAddr().String())
	if err != nil {
		fmt.Println(err)
		return
	}
	defer c.Close()
	if err := c.Register(ctx, valve.ServerInfo{GameDir: "cstrike", Map: "de_dust"}); err != nil {
		fmt.Println(err)
		return
	}
	servers, err := c.List(ctx, valve.RegionAll, `\map\de_dust`)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("servers:", len(servers))

	// Stop the server: cancel its context and wait for Serve to return.
	stop()
	fmt.Println("serve:", <-done)

	// These counters are settled: the server counts them before it writes the
	// reply that the client waited for. Replies is counted after the write,
	// so it is only settled once Serve has returned.
	s := srv.Stats()
	fmt.Println("challenges:", s.Challenges)
	fmt.Println("registrations:", s.Registrations)
	fmt.Println("list requests:", s.ListRequests)
	fmt.Println("replies:", s.Replies)
	// Output:
	// servers: 1
	// serve: <nil>
	// challenges: 1
	// registrations: 1
	// list requests: 1
	// replies: 2
}

// The status package serves the counters and the server list over HTTP.
// Handler lets you mount it in your own mux; ListenAndServe runs it on an address.
func Example_statusPage() {
	ctx := context.Background()
	st, err := store.Open(ctx, "memory", store.Options{
		HeartbeatExpiration: 10 * time.Minute,
		ChallengeExpiration: 30 * time.Second,
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer st.Close(ctx)

	ep, _ := valve.ParseEndpoint("10.0.0.1:27015")
	_, _ = st.UpsertServer(ctx, ep, valve.ServerInfo{GameDir: "cstrike", Map: "de_dust"})

	srv := server.New(st)
	page := status.New(status.Config{Version: "example", Store: st, Stats: srv.Stats})

	rec := httptest.NewRecorder()
	page.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/status", nil))

	var body struct {
		Version string `json:"version"`
		Servers struct {
			Count int `json:"count"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(rec.Code, rec.Header().Get("Content-Type"))
	fmt.Println(body.Version, body.Servers.Count)
	// Output:
	// 200 application/json; charset=utf-8
	// example 1
}
