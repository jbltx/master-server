// Package server implements a UDP master server for Valve's legacy Master
// Server Query Protocol on top of the valve wire format and a store.Store.
package server

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jbltx/master-server/store"
	"github.com/jbltx/master-server/valve"
)

// DefaultPageSize is the number of servers per list reply. It equals
// MaxPageSize so that a client lists many servers with few requests, which
// matters when requests are rate limited.
const DefaultPageSize = MaxPageSize

// MaxPageSize is the largest page size. A full final page (header, 231
// endpoints and the end marker) is 1398 bytes, within 1400.
const MaxPageSize = 231

// Default rate limits, used when WithRateLimit or WithGlobalRateLimit is not given.
const (
	// DefaultRateLimit is the datagrams per second accepted from one IPv4 address.
	DefaultRateLimit = 10
	// DefaultRateBurst is the datagrams one IPv4 address may send at once.
	DefaultRateBurst = 60
	// DefaultGlobalRateLimit is the datagrams per second accepted from all senders.
	DefaultGlobalRateLimit = 5000
)

const (
	defaultRequestTimeout = 5 * time.Second
	defaultWorkers        = 8
	readBufferSize        = 2048
	queueSizePerWorker    = 1024
	minReadBackoff        = 5 * time.Millisecond
	maxReadBackoff        = 500 * time.Millisecond
	dropSummaryInterval   = 10 * time.Second
)

// Stats is a snapshot of the server's counters since it was created.
type Stats struct {
	Received      uint64 // datagrams read
	RateLimited   uint64 // dropped by the per-address limit
	GlobalLimited uint64 // dropped by the global limit
	QueueFull     uint64 // dropped because a worker queue was full
	NotIPv4       uint64 // dropped because the sender was not IPv4
	Malformed     uint64 // dropped because they did not parse, or had an unknown first byte
	StoreErrors   uint64 // packets that failed on a store error
	ListRequests  uint64 // list requests answered
	Challenges    uint64 // challenges issued
	Registrations uint64 // servers newly registered
	Refreshes     uint64 // registrations that refreshed a known server
	BadChallenges uint64 // registrations with a missing or wrong challenge
	Quits         uint64 // quit packets that removed a server
	Replies       uint64 // datagrams sent
}

type counters struct {
	received, rateLimited, globalLimited, queueFull, notIPv4, malformed,
	storeErrors, listRequests, challenges, registrations, refreshes,
	badChallenges, quits, replies atomic.Uint64
}

// Server answers master server queries and keeps its state in a store.Store.
type Server struct {
	st             store.Store
	log            *slog.Logger
	pageSize       int
	requestTimeout time.Duration
	workers        int
	rate           float64
	burst          int
	globalRate     float64

	stats counters

	// echoes remembers the echo number of each sender's latest Xash3D FWGS
	// challenge request; see echoTable.
	echoes *echoTable

	// readFrom replaces conn.ReadFromUDP when set; tests use it to inject read errors.
	readFrom func(conn *net.UDPConn, buf []byte) (int, *net.UDPAddr, error)
}

// Option configures a Server.
type Option func(*Server)

// WithLogger sets the logger. The default is slog.Default().
func WithLogger(l *slog.Logger) Option {
	return func(s *Server) {
		if l != nil {
			s.log = l
		}
	}
}

// WithPageSize sets the number of servers per list reply, clamped to 1..MaxPageSize.
func WithPageSize(n int) Option {
	return func(s *Server) { s.pageSize = min(max(n, 1), MaxPageSize) }
}

// WithRequestTimeout sets the store deadline for handling one packet. The default is 5s.
func WithRequestTimeout(d time.Duration) Option {
	return func(s *Server) {
		if d > 0 {
			s.requestTimeout = d
		}
	}
}

// WithWorkers sets the number of packet handler goroutines. The default is 8, the minimum 1.
func WithWorkers(n int) Option {
	return func(s *Server) { s.workers = max(n, 1) }
}

// WithRateLimit sets the per-address token bucket: perSecond datagrams per
// second from one IPv4 address (any port), with bursts of up to burst
// datagrams (minimum 1). Datagrams over the limit are dropped. perSecond <= 0
// turns the limit off. The defaults are DefaultRateLimit and DefaultRateBurst.
func WithRateLimit(perSecond float64, burst int) Option {
	return func(s *Server) {
		s.rate = perSecond
		s.burst = max(burst, 1)
	}
}

// WithGlobalRateLimit caps the datagrams accepted per second from all senders
// together, with a burst of one second's worth (minimum 1). perSecond <= 0
// turns the limit off. The default is DefaultGlobalRateLimit.
func WithGlobalRateLimit(perSecond float64) Option {
	return func(s *Server) { s.globalRate = perSecond }
}

// New returns a Server that keeps its state in st. The caller owns st and closes it.
func New(st store.Store, opts ...Option) *Server {
	s := &Server{
		st:             st,
		log:            slog.Default(),
		pageSize:       DefaultPageSize,
		requestTimeout: defaultRequestTimeout,
		workers:        defaultWorkers,
		rate:           DefaultRateLimit,
		burst:          DefaultRateBurst,
		globalRate:     DefaultGlobalRateLimit,
		echoes:         newEchoTable(maxEchoEntries, echoTTL, nil),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Stats returns a snapshot of the server's counters. It is safe to call from
// any goroutine at any time.
func (s *Server) Stats() Stats {
	c := &s.stats
	return Stats{
		Received:      c.received.Load(),
		RateLimited:   c.rateLimited.Load(),
		GlobalLimited: c.globalLimited.Load(),
		QueueFull:     c.queueFull.Load(),
		NotIPv4:       c.notIPv4.Load(),
		Malformed:     c.malformed.Load(),
		StoreErrors:   c.storeErrors.Load(),
		ListRequests:  c.listRequests.Load(),
		Challenges:    c.challenges.Load(),
		Registrations: c.registrations.Load(),
		Refreshes:     c.refreshes.Load(),
		BadChallenges: c.badChallenges.Load(),
		Quits:         c.quits.Load(),
		Replies:       c.replies.Load(),
	}
}

// ListenAndServe binds a udp4 socket on addr (for example ":27010") and serves until ctx is done.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	ua, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return fmt.Errorf("server: resolve %q: %w", addr, err)
	}
	conn, err := net.ListenUDP("udp4", ua)
	if err != nil {
		return fmt.Errorf("server: listen %q: %w", addr, err)
	}
	s.log.Info("master server listening", slog.String("addr", conn.LocalAddr().String()))
	return s.Serve(ctx, conn)
}

type datagram struct {
	addr    *net.UDPAddr
	from    valve.Endpoint
	payload []byte
}

// Serve handles packets from conn until ctx is done, then closes conn. It returns nil when stopped by ctx.
//
// Each worker owns a bounded queue, and every datagram goes to the worker
// chosen by its sender, so packets from one endpoint are handled in arrival
// order and a flooding source can fill only its own queue. Before queueing,
// the reader applies the global and per-address rate limits.
func (s *Server) Serve(ctx context.Context, conn *net.UDPConn) error {
	queues := make([]chan datagram, s.workers)
	var wg sync.WaitGroup
	for i := range queues {
		q := make(chan datagram, queueSizePerWorker)
		queues[i] = q
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range q {
				if ctx.Err() != nil {
					continue // abandon the backlog on shutdown
				}
				s.serveOne(ctx, conn, d)
			}
		}()
	}

	stop := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-ctx.Done():
		case <-stop:
		}
		conn.Close()
	}()

	err := s.readLoop(ctx, conn, queues)
	close(stop)
	<-watcherDone
	for _, q := range queues {
		close(q)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (s *Server) read(conn *net.UDPConn, buf []byte) (int, *net.UDPAddr, error) {
	if s.readFrom != nil {
		return s.readFrom(conn, buf)
	}
	return conn.ReadFromUDP(buf)
}

// dropSummary counts the datagrams the reader dropped since its last summary
// log line, which it writes at most once per dropSummaryInterval.
type dropSummary struct {
	rateLimited, globalLimited, queueFull uint64
	last                                  time.Time
}

func (s *Server) noteDrop(d *dropSummary) {
	now := time.Now()
	if now.Sub(d.last) < dropSummaryInterval {
		return
	}
	attrs := []any{
		slog.Uint64("rate_limited", d.rateLimited),
		slog.Uint64("global_limited", d.globalLimited),
		slog.Uint64("queue_full", d.queueFull),
	}
	if !d.last.IsZero() {
		attrs = append(attrs, slog.Duration("since", now.Sub(d.last)))
	}
	s.log.Warn("datagrams dropped", attrs...)
	*d = dropSummary{last: now}
}

// readLoop reads datagrams until ctx is done or conn is closed. Other read
// errors, such as an ICMP port unreachable reported on the next read, are
// logged and retried after a backoff.
func (s *Server) readLoop(ctx context.Context, conn *net.UDPConn, queues []chan datagram) error {
	buf := make([]byte, readBufferSize)
	lim := newRateLimiter(s.rate, s.burst, s.globalRate, maxLimiterEntries, nil)
	var drops dropSummary
	backoff := time.Duration(0)
	for {
		n, addr, err := s.read(conn, buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return fmt.Errorf("server: read: %w", err)
			}
			backoff = min(max(backoff*2, minReadBackoff), maxReadBackoff)
			s.log.Warn("read error, retrying", slog.Any("err", err), slog.Duration("backoff", backoff))
			t := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				t.Stop()
				return nil
			case <-t.C:
			}
			continue
		}
		backoff = 0
		s.stats.received.Add(1)
		from, err := valve.EndpointFromUDPAddr(addr)
		if err != nil {
			s.stats.notIPv4.Add(1)
			continue
		}
		switch lim.allow(from.IP) {
		case globalLimited:
			s.stats.globalLimited.Add(1)
			drops.globalLimited++
			s.noteDrop(&drops)
			continue
		case addrLimited:
			s.stats.rateLimited.Add(1)
			drops.rateLimited++
			s.noteDrop(&drops)
			continue
		}
		d := datagram{addr: addr, from: from, payload: append([]byte(nil), buf[:n]...)}
		select {
		case queues[from.Key()%uint64(len(queues))] <- d:
		default:
			s.stats.queueFull.Add(1)
			drops.queueFull++
			s.noteDrop(&drops)
		}
	}
}

func (s *Server) serveOne(ctx context.Context, conn *net.UDPConn, d datagram) {
	from := d.from
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("packet handler panicked", slog.String("from", from.String()), slog.Any("panic", r))
		}
	}()
	pctx, cancel := context.WithTimeout(ctx, s.requestTimeout)
	defer cancel()
	reply := s.handle(pctx, from, d.payload)
	if reply == nil {
		return
	}
	if _, err := conn.WriteToUDP(reply, d.addr); err != nil {
		if ctx.Err() == nil {
			s.log.Warn("write reply", slog.String("to", from.String()), slog.Any("err", err))
		}
		return
	}
	s.stats.replies.Add(1)
}

// handle processes one packet from an IPv4 sender and returns the reply to
// send, or nil for none.
func (s *Server) handle(ctx context.Context, from valve.Endpoint, packet []byte) []byte {
	if len(packet) == 0 {
		s.stats.malformed.Add(1)
		s.log.Debug("empty datagram dropped", slog.String("from", from.String()))
		return nil
	}
	switch packet[0] {
	case valve.RequestServerListHeader:
		return s.handleList(ctx, from, packet)
	case valve.RequestJoinHeader:
		return s.handleChallengeRequest(ctx, from, packet)
	case valve.RequestChallengeHeader:
		return s.handleRegistration(ctx, from, packet)
	case valve.RequestQuitHeader:
		if valve.IsQuit(packet) {
			s.handleQuit(ctx, from)
		} else {
			s.stats.malformed.Add(1)
			s.log.Debug("malformed quit dropped", slog.String("from", from.String()), slog.Int("len", len(packet)))
		}
		return nil
	default:
		s.stats.malformed.Add(1)
		s.log.Debug("unknown packet dropped", slog.String("from", from.String()), slog.Int("first", int(packet[0])))
		return nil
	}
}

func (s *Server) handleList(ctx context.Context, from valve.Endpoint, packet []byte) []byte {
	req, err := valve.ParseListRequest(packet)
	if err != nil {
		s.stats.malformed.Add(1)
		s.log.Debug("malformed list request", slog.String("from", from.String()), slog.Any("err", err))
		return nil
	}
	filter := valve.ParseFilter(req.Filter)
	collapse := filter.CollapseAddr()
	// With collapse_addr_hash, keep the first server of each IP address. The
	// store calls match in ascending key order (ip<<16 | port), so servers on
	// one IP are adjacent and remembering the last accepted IP is enough. The
	// seed's IP counts as accepted: the previous page ended with it.
	var lastIP [4]byte
	haveLast := collapse && !req.Seed.IsZero()
	if haveLast {
		lastIP = req.Seed.IP
	}
	match := func(srv store.Server) bool {
		if !filter.Match(req.Region, srv.Endpoint, srv.Info) {
			return false
		}
		if collapse {
			if haveLast && srv.Endpoint.IP == lastIP {
				return false
			}
			lastIP, haveLast = srv.Endpoint.IP, true
		}
		return true
	}
	servers, err := s.st.ListServers(ctx, req.Seed, s.pageSize+1, match)
	if err != nil {
		s.stats.storeErrors.Add(1)
		s.log.Error("list servers", slog.String("from", from.String()), slog.Any("err", err))
		return nil
	}
	final := len(servers) <= s.pageSize
	if !final {
		servers = servers[:s.pageSize]
	}
	eps := make([]valve.Endpoint, len(servers))
	for i, srv := range servers {
		eps[i] = srv.Endpoint
	}
	s.stats.listRequests.Add(1)
	return valve.MarshalListResponse(eps, final)
}

func (s *Server) handleChallengeRequest(ctx context.Context, from valve.Endpoint, packet []byte) []byte {
	req, err := valve.ParseChallengeRequest(packet)
	if err != nil {
		s.stats.malformed.Add(1)
		s.log.Debug("malformed challenge request", slog.String("from", from.String()), slog.Any("err", err))
		return nil
	}
	if req.HasEcho {
		s.echoes.put(from, req.Echo)
	} else {
		s.echoes.forget(from)
	}
	challenge, ok := s.issueChallenge(ctx, from)
	if !ok {
		return nil
	}
	if req.HasEcho {
		return valve.MarshalChallengeResponseEcho(challenge, req.Echo)
	}
	return valve.MarshalChallengeResponse(challenge)
}

// newChallenge returns a random challenge in 1..2^31-1, which reads the same
// whether a server prints it as a signed or an unsigned decimal.
func newChallenge() (int32, error) {
	var b [4]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		if c := int32(binary.LittleEndian.Uint32(b[:]) & 0x7FFFFFFF); c != 0 {
			return c, nil
		}
	}
}

// issueChallenge generates a challenge and records it as pending for from.
func (s *Server) issueChallenge(ctx context.Context, from valve.Endpoint) (int32, bool) {
	challenge, err := newChallenge()
	if err != nil {
		s.log.Error("generate challenge", slog.Any("err", err))
		return 0, false
	}
	if err := s.st.PutChallenge(ctx, from, challenge); err != nil {
		s.stats.storeErrors.Add(1)
		s.log.Error("store challenge", slog.String("from", from.String()), slog.Any("err", err))
		return 0, false
	}
	s.stats.challenges.Add(1)
	return challenge, true
}

func (s *Server) handleRegistration(ctx context.Context, from valve.Endpoint, packet []byte) []byte {
	info, err := valve.ParseRegistration(packet)
	if err != nil {
		s.stats.malformed.Add(1)
		s.log.Debug("malformed registration", slog.String("from", from.String()), slog.Any("err", err))
		return nil
	}
	want, found, err := s.st.TakeChallenge(ctx, from)
	if err != nil {
		s.stats.storeErrors.Add(1)
		s.log.Error("take challenge", slog.String("from", from.String()), slog.Any("err", err))
		return nil
	}
	if !found || want != info.Challenge {
		s.stats.badChallenges.Add(1)
		s.log.Debug("registration with invalid challenge", slog.String("from", from.String()), slog.Bool("pending", found))
		challenge := want
		if found {
			// A wrong challenge must not use up the pending one: anyone can
			// forge the sender's address. Put the same challenge back and
			// send it again. Putting it back restarts its expiry time. It is
			// not a new challenge, so the challenges counter does not grow.
			if err := s.st.PutChallenge(ctx, from, want); err != nil {
				s.stats.storeErrors.Add(1)
				s.log.Error("store challenge", slog.String("from", from.String()), slog.Any("err", err))
				return nil
			}
		} else {
			var ok bool
			if challenge, ok = s.issueChallenge(ctx, from); !ok {
				return nil
			}
		}
		// A sender that asked in the Xash3D FWGS form expects its number back.
		if echo, ok := s.echoes.get(from); ok {
			return valve.MarshalChallengeResponseEcho(challenge, echo)
		}
		return valve.MarshalChallengeResponse(challenge)
	}
	created, err := s.st.UpsertServer(ctx, from, info)
	if err != nil {
		s.stats.storeErrors.Add(1)
		s.log.Error("upsert server", slog.String("from", from.String()), slog.Any("err", err))
		return nil
	}
	s.echoes.forget(from)
	msg, level := "server refreshed", slog.LevelDebug
	if created {
		msg, level = "server registered", slog.LevelInfo
		s.stats.registrations.Add(1)
	} else {
		s.stats.refreshes.Add(1)
	}
	s.log.Log(ctx, level, msg, slog.String("endpoint", from.String()), slog.String("gamedir", info.GameDir), slog.String("map", info.Map))
	return nil
}

func (s *Server) handleQuit(ctx context.Context, from valve.Endpoint) {
	s.echoes.forget(from)
	deleted, err := s.st.DeleteServer(ctx, from)
	if err != nil {
		s.stats.storeErrors.Add(1)
		s.log.Error("delete server", slog.String("from", from.String()), slog.Any("err", err))
		return
	}
	level := slog.LevelDebug // anyone can send a quit for an unlisted address
	if deleted {
		s.stats.quits.Add(1)
		level = slog.LevelInfo
	}
	s.log.Log(ctx, level, "server quit", slog.String("endpoint", from.String()), slog.Bool("registered", deleted))
}
