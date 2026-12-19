package client

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jbltx/master-server/valve"
)

// sampleServer is the registration JOIN sends.
var sampleServer = valve.ServerInfo{
	Protocol: 7,
	Players:  1,
	Max:      4,
	GameDir:  "cstrike",
	Map:      "de_dust",
	OS:       valve.Linux,
	Region:   valve.RegionAll,
	Type:     "d",
	Version:  "1.0.0.28",
	Product:  "cstrike",
}

const replHelp = `commands:
  LIST [filter]  list servers in every region, optionally filtered
  JOIN           register this socket as a sample cstrike server
  QUIT           tell the master this socket's server is shutting down
  HELP           show this help
  STOP           exit
`

// ErrCommandFailed is returned by RunREPL at STOP or end of input when at
// least one command failed during the session.
var ErrCommandFailed = errors.New("client: one or more commands failed")

// readResult is one line read from the REPL input.
type readResult struct {
	line string
	ok   bool
	err  error
}

// RunREPL reads commands from in and writes results to out until STOP or EOF.
// Commands are LIST [filter], JOIN, QUIT, HELP and STOP, case-insensitive.
// A failing command prints its error and the loop continues with the next
// command. A command fails when LIST, JOIN or QUIT returns an error, or when it
// is unknown.
//
// At STOP or EOF it returns ErrCommandFailed if any command failed, else nil.
// It returns ctx.Err() as soon as ctx is done, even while waiting for a line,
// and the error of a failed read from in or write to out. After it returns on
// a done ctx, a read on in may still be pending in a background goroutine.
func RunREPL(ctx context.Context, c *Client, in io.Reader, out io.Writer) error {
	// The reader goroutine reads exactly one line per request on next, so
	// nothing is read ahead of the commands the loop runs.
	next := make(chan struct{})
	res := make(chan readResult, 1)
	defer close(next)
	go func() {
		sc := bufio.NewScanner(in)
		for range next {
			ok := sc.Scan()
			res <- readResult{sc.Text(), ok, sc.Err()}
			if !ok {
				return
			}
		}
	}()
	failed := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := io.WriteString(out, ">> "); err != nil {
			return err
		}
		next <- struct{}{}
		var r readResult
		select {
		case r = <-res:
		case <-ctx.Done():
			if _, err := io.WriteString(out, "\n"); err != nil {
				return err
			}
			return ctx.Err()
		}
		if !r.ok {
			if r.err != nil {
				return fmt.Errorf("client: read command: %w", r.err)
			}
			if _, err := io.WriteString(out, "\n"); err != nil {
				return err
			}
			if failed {
				return ErrCommandFailed
			}
			return nil
		}
		line := strings.TrimSpace(r.line)
		cmd, arg, _ := strings.Cut(line, " ")
		arg = strings.TrimSpace(arg)
		var err error
		switch strings.ToUpper(cmd) {
		case "":
		case "STOP":
			if failed {
				return ErrCommandFailed
			}
			return nil
		case "HELP":
			if _, err := io.WriteString(out, replHelp); err != nil {
				return err
			}
		case "LIST":
			var eps []valve.Endpoint
			eps, err = c.List(ctx, valve.RegionAll, arg)
			if err == nil {
				for _, e := range eps {
					if _, werr := fmt.Fprintln(out, e); werr != nil {
						return werr
					}
				}
				if _, werr := fmt.Fprintf(out, "%d servers\n", len(eps)); werr != nil {
					return werr
				}
			}
		case "JOIN":
			if err = c.Register(ctx, sampleServer); err == nil {
				if _, werr := fmt.Fprintf(out, "registered %v\n", c.LocalAddr()); werr != nil {
					return werr
				}
			}
		case "QUIT":
			if err = c.Quit(ctx); err == nil {
				if _, werr := fmt.Fprintf(out, "quit sent for %v\n", c.LocalAddr()); werr != nil {
					return werr
				}
			}
		default:
			failed = true
			if _, werr := fmt.Fprintf(out, "unknown command %q, type HELP\n", cmd); werr != nil {
				return werr
			}
		}
		if err != nil {
			failed = true
			if _, werr := fmt.Fprintf(out, "error: %v\n", err); werr != nil {
				return werr
			}
		}
	}
}
