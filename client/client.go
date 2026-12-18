// Package client is a small client for Valve's legacy Master Server Query
// Protocol. It can list servers and act as a game server registering with a
// master. All encoding and decoding goes through package valve.
package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/jbltx/master-server/valve"
)

// MaxPages is the most list pages List requests before giving up.
const MaxPages = 10000

// ErrTimeout is returned, wrapped, when a request gets no reply after every
// retry. The returned error also wraps os.ErrDeadlineExceeded.
var ErrTimeout = errors.New("client: no reply from master server")

const (
	defaultTimeout = 3 * time.Second
	defaultRetries = 1
	maxDatagram    = 65535
)

// Client talks to one master server over one UDP socket. The master
// identifies a game server by this socket's address. A Client is not safe for
// concurrent use.
type Client struct {
	conn    *net.UDPConn
	timeout time.Duration
	retries int
	buf     []byte
}

// Option configures a Client.
type Option func(*Client)

// WithTimeout sets how long to wait for each reply. Default 3 seconds.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithRetries sets how many times a request is re-sent after a reply timeout. Default 1.
func WithRetries(n int) Option {
	return func(c *Client) {
		if n < 0 {
			n = 0
		}
		c.retries = n
	}
}

// Dial opens a UDP socket to the master server at addr ("host:port", IPv4).
func Dial(addr string, opts ...Option) (*Client, error) {
	raddr, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return nil, fmt.Errorf("client: resolve %q: %w", addr, err)
	}
	conn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return nil, fmt.Errorf("client: dial %q: %w", addr, err)
	}
	c := &Client{conn: conn, timeout: defaultTimeout, retries: defaultRetries, buf: make([]byte, maxDatagram)}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// Close closes the socket.
func (c *Client) Close() error { return c.conn.Close() }

// LocalAddr returns the client's own socket address.
func (c *Client) LocalAddr() net.Addr { return c.conn.LocalAddr() }

// RemoteAddr returns the master server's address.
func (c *Client) RemoteAddr() net.Addr { return c.conn.RemoteAddr() }

// send writes one datagram, honouring ctx.
func (c *Client) send(ctx context.Context, req []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := c.conn.Write(req); err != nil {
		return fmt.Errorf("client: send: %w", err)
	}
	return nil
}

// roundTrip sends req and returns the next reply, re-sending after each reply
// timeout up to the retry count. Datagrams already queued are discarded before
// the first send; a duplicate reply that arrives after the call returns is not
// caught. The returned slice is valid until the next call.
func (c *Client) roundTrip(ctx context.Context, req []byte) ([]byte, error) {
	if err := c.drain(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = c.conn.SetReadDeadline(time.Now())
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if err := c.send(ctx, req); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(c.timeout)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		if err := c.conn.SetReadDeadline(deadline); err != nil {
			return nil, fmt.Errorf("client: set deadline: %w", err)
		}
		// Re-check after setting the deadline so a cancel racing with it is not lost.
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := c.conn.Read(c.buf)
		if err == nil {
			return c.buf[:n], nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		// The read deadline can fire a moment before ctx's own timer does.
		if d, ok := ctx.Deadline(); ok && !time.Now().Before(d) {
			return nil, context.DeadlineExceeded
		}
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			return nil, fmt.Errorf("client: receive: %w", err)
		}
		lastErr = err
	}
	return nil, fmt.Errorf("%w after %d attempts: %w", ErrTimeout, c.retries+1, lastErr)
}

// drainWait bounds each drain read. A deadline already in the past makes Go
// fail the read without looking at the socket, so a tiny future one is used.
const drainWait = time.Millisecond

// drain discards every datagram already queued on the socket, waiting at most
// drainWait once the queue is empty. Callers set their own deadline afterwards.
func (c *Client) drain() error {
	if testHookBeforeDrain != nil {
		testHookBeforeDrain()
	}
	for {
		if err := c.conn.SetReadDeadline(time.Now().Add(drainWait)); err != nil {
			return fmt.Errorf("client: set deadline: %w", err)
		}
		if _, err := c.conn.Read(c.buf); err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return nil
			}
			return fmt.Errorf("client: drain: %w", err)
		}
	}
}

// testHookBeforeDrain, when set by tests, runs at the start of each drain.
var testHookBeforeDrain func()

// List returns every server the master reports for region and filter, following pages until the end-of-list marker.
func (c *Client) List(ctx context.Context, region valve.Region, filter string) ([]valve.Endpoint, error) {
	var all []valve.Endpoint
	var seed valve.Endpoint
	for page := 0; page < MaxPages; page++ {
		reply, err := c.roundTrip(ctx, valve.ListRequest{Region: region, Seed: seed, Filter: filter}.Marshal())
		if err != nil {
			return nil, fmt.Errorf("client: list page %d: %w", page+1, err)
		}
		eps, final, err := valve.ParseListResponse(reply)
		if err != nil {
			return nil, fmt.Errorf("client: list page %d: %w", page+1, err)
		}
		all = append(all, eps...)
		if final {
			return all, nil
		}
		if len(eps) == 0 {
			return nil, fmt.Errorf("client: list page %d is empty but not final", page+1)
		}
		last := eps[len(eps)-1]
		if last == seed {
			return nil, fmt.Errorf("client: list page %d does not advance past seed %v", page+1, seed)
		}
		seed = last
	}
	return nil, fmt.Errorf("client: list did not end after %d pages", MaxPages)
}

// Challenge requests a challenge number from the master.
func (c *Client) Challenge(ctx context.Context) (int32, error) {
	reply, err := c.roundTrip(ctx, valve.MarshalChallengeRequest())
	if err != nil {
		return 0, fmt.Errorf("client: challenge: %w", err)
	}
	n, err := valve.ParseChallengeResponse(reply)
	if err != nil {
		return 0, fmt.Errorf("client: challenge: %w", err)
	}
	return n, nil
}

// Register runs the challenge exchange and sends info as this socket's
// registration. info.Challenge is replaced by the number received. The master
// sends no acknowledgement, so success means only that the packet was sent.
func (c *Client) Register(ctx context.Context, info valve.ServerInfo) error {
	ch, err := c.Challenge(ctx)
	if err != nil {
		return fmt.Errorf("client: register: %w", err)
	}
	info.Challenge = ch
	if err := c.send(ctx, info.MarshalRegistration()); err != nil {
		return fmt.Errorf("client: register: %w", err)
	}
	return nil
}

// Quit tells the master this socket's server is shutting down.
func (c *Client) Quit(ctx context.Context) error {
	if err := c.send(ctx, valve.MarshalQuit()); err != nil {
		return fmt.Errorf("client: quit: %w", err)
	}
	return nil
}
