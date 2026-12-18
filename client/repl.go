package client

import (
	"bufio"
	"context"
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

// RunREPL reads commands from in and writes results to out until STOP or EOF.
// Commands are LIST [filter], JOIN, QUIT, HELP and STOP, case-insensitive.
// A failing command prints its error and the loop continues. It returns nil on
// STOP or EOF, ctx.Err() if ctx is done between commands, and the error of a
// failed read from in or write to out.
func RunREPL(ctx context.Context, c *Client, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := io.WriteString(out, ">> "); err != nil {
			return err
		}
		if !sc.Scan() {
			if err := sc.Err(); err != nil {
				return fmt.Errorf("client: read command: %w", err)
			}
			_, err := io.WriteString(out, "\n")
			return err
		}
		line := strings.TrimSpace(sc.Text())
		cmd, arg, _ := strings.Cut(line, " ")
		arg = strings.TrimSpace(arg)
		var err error
		switch strings.ToUpper(cmd) {
		case "":
		case "STOP":
			return nil
		case "HELP":
			_, err = io.WriteString(out, replHelp)
		case "LIST":
			var eps []valve.Endpoint
			eps, err = c.List(ctx, valve.RegionAll, arg)
			if err == nil {
				for _, e := range eps {
					fmt.Fprintln(out, e)
				}
				_, err = fmt.Fprintf(out, "%d servers\n", len(eps))
			}
		case "JOIN":
			if err = c.Register(ctx, sampleServer); err == nil {
				_, err = fmt.Fprintf(out, "registered %v\n", c.LocalAddr())
			}
		case "QUIT":
			if err = c.Quit(ctx); err == nil {
				_, err = fmt.Fprintf(out, "quit sent for %v\n", c.LocalAddr())
			}
		default:
			_, err = fmt.Fprintf(out, "unknown command %q, type HELP\n", cmd)
		}
		if err != nil {
			if _, werr := fmt.Fprintf(out, "error: %v\n", err); werr != nil {
				return werr
			}
		}
	}
}
