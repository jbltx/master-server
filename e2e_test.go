package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jbltx/master-server/client"
	"github.com/jbltx/master-server/valve"
)

// buildBinary compiles the command into a temp directory.
func buildBinary(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end test skipped in -short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("end-to-end test needs SIGINT")
	}
	bin := filepath.Join(t.TempDir(), "master-server")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// freeUDPPort returns a UDP port on 127.0.0.1 that was free a moment ago.
func freeUDPPort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

// freeTCPPort returns a TCP port on 127.0.0.1 that was free a moment ago.
func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// writeConfig writes content to a fresh config file and returns its path.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// serverEnv is the environment for a server process: HOME set to home and
// every MASTERSERVER_ variable of the test process disabled.
func serverEnv(home string) []string {
	env := append(os.Environ(), "HOME="+home)
	for i, kv := range env {
		if strings.HasPrefix(kv, "MASTERSERVER_") {
			env[i] = "IGNORED_" + kv
		}
	}
	return env
}

// startedServer is a running master-server process.
type startedServer struct {
	cmd    *exec.Cmd
	stderr *bytes.Buffer
	done   chan error
}

// startServer runs bin with args and HOME set to home, and waits until it
// answers a LIST.
func startServer(t *testing.T, bin, home string, port int, args ...string) *startedServer {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = serverEnv(home)
	s := &startedServer{cmd: cmd, stderr: new(bytes.Buffer), done: make(chan error, 1)}
	cmd.Stderr = s.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { s.done <- cmd.Wait() }()
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			<-s.done
		}
		if t.Failed() {
			t.Logf("server stderr:\n%s", s.stderr)
		}
	})
	waitReady(t, s, port)
	return s
}

func waitReady(t *testing.T, s *startedServer, port int) {
	t.Helper()
	addr := "127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-s.done:
			s.done <- err
			t.Fatalf("server exited early: %v", err)
		default:
		}
		c, err := client.Dial(addr, client.WithTimeout(200*time.Millisecond), client.WithRetries(0))
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.List(context.Background(), valve.RegionAll, "")
		c.Close()
		if err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("server not ready in time")
}

// stop sends SIGINT and asserts a zero exit status within a few seconds.
func (s *startedServer) stop(t *testing.T) {
	t.Helper()
	if err := s.cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-s.done:
		if err != nil {
			t.Fatalf("server exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not exit within 5s of SIGINT")
	}
}

func TestE2E(t *testing.T) {
	bin := buildBinary(t)

	t.Run("ConfigFileAndClient", func(t *testing.T) {
		home := t.TempDir()
		port := freeUDPPort(t)
		cfgFile := filepath.Join(t.TempDir(), "config.yaml")
		cfg := "port: 1\nhost: 127.0.0.1\nheartbeatexpiration: 600\nchallengeexpiration: 30\ndatabase:\n  driver: memory\n"
		if err := os.WriteFile(cfgFile, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		srv := startServer(t, bin, home, port, "-c", cfgFile, "-p", strconv.Itoa(port), "-v")
		addr := "127.0.0.1:" + strconv.Itoa(port)

		script := strings.Join([]string{
			"JOIN",
			"LIST",
			`LIST \gamedir\cstrike`,
			`LIST \gamedir\valve`,
			"QUIT",
			"LIST",
		}, "\n") + "\n"
		cl := exec.Command(bin, "client", addr)
		cl.Env = append(os.Environ(), "HOME="+home)
		cl.Stdin = strings.NewReader(script)
		out, err := cl.CombinedOutput()
		if err != nil {
			t.Fatalf("client: %v\n%s", err, out)
		}
		text := string(out)
		var registered string
		var counts []string
		listed := 0
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(strings.TrimPrefix(line, ">> "))
			if r, ok := strings.CutPrefix(line, "registered "); ok {
				registered = r
			} else if registered != "" && line == registered {
				listed++
			}
			if strings.HasSuffix(line, " servers") {
				counts = append(counts, line)
			}
		}
		if registered == "" {
			t.Fatalf("no registration in output:\n%s", text)
		}
		want := []string{"1 servers", "1 servers", "0 servers", "0 servers"}
		if strings.Join(counts, ",") != strings.Join(want, ",") {
			t.Fatalf("list counts = %v, want %v\n%s", counts, want, text)
		}
		if listed != 2 {
			t.Fatalf("registered address %s listed %d times, want 2 (LIST and the matching filter):\n%s", registered, listed, text)
		}
		if strings.Contains(text, "error:") {
			t.Fatalf("client reported an error:\n%s", text)
		}

		conn, err := net.Dial("udp4", addr)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range [][]byte{{}, {0x31}, {0xff, 0xff, 0xff, 0xff}, []byte("garbage\x00\x00"), bytes.Repeat([]byte{0x71}, 2000)} {
			if _, err := conn.Write(p); err != nil {
				t.Fatal(err)
			}
		}
		conn.Close()
		c, err := client.Dial(addr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.List(context.Background(), valve.RegionAll, ""); err != nil {
			t.Fatalf("list after malformed datagrams: %v", err)
		}
		c.Close()

		srv.stop(t)
		if _, err := os.Stat(filepath.Join(home, ".master-server")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("HOME/.master-server exists or stat failed: %v", err)
		}
	})

	t.Run("DefaultConfigWritten", func(t *testing.T) {
		home := t.TempDir()
		port := freeUDPPort(t)
		srv := startServer(t, bin, home, port, "-p", strconv.Itoa(port))
		srv.stop(t)
		dir := filepath.Join(home, ".master-server")
		for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "config.yaml"): 0o600} {
			fi, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := fi.Mode().Perm(); got != want {
				t.Fatalf("%s mode = %v, want %v", path, got, want)
			}
		}
	})

	t.Run("StatusPage", func(t *testing.T) {
		home := t.TempDir()
		port := freeUDPPort(t)
		httpPort := freeTCPPort(t)
		cfgFile := writeConfig(t, fmt.Sprintf("port: %d\nhost: 127.0.0.1\ndashboard:\n  port: %d\n", port, httpPort))
		srv := startServer(t, bin, home, port, "-c", cfgFile)
		addr := "127.0.0.1:" + strconv.Itoa(port)

		c, err := client.Dial(addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		info := valve.ServerInfo{Protocol: 48, Max: 16, GameDir: "cstrike", Map: "de_dust2", Type: "d", OS: valve.Linux, Region: valve.RegionAll, Version: "1.0", Product: "cstrike"}
		if err := c.Register(context.Background(), info); err != nil {
			t.Fatalf("register: %v", err)
		}
		endpoint := c.LocalAddr().String()

		base := "http://127.0.0.1:" + strconv.Itoa(httpPort)
		hc := &http.Client{Timeout: 2 * time.Second}
		get := func(path string) (int, string, string, error) {
			resp, err := hc.Get(base + path)
			if err != nil {
				return 0, "", "", err
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			return resp.StatusCode, resp.Header.Get("Content-Type"), string(body), err
		}

		// Poll until the page is up and lists the registered server.
		var lastErr error
		found := false
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			code, ctype, body, err := get("/api/status")
			if err != nil {
				lastErr = err
				continue
			}
			if code != http.StatusOK || !strings.HasPrefix(ctype, "application/json") {
				t.Fatalf("GET /api/status = %d %q:\n%s", code, ctype, body)
			}
			var st struct {
				Servers struct {
					List []struct {
						Endpoint string `json:"endpoint"`
					} `json:"list"`
				} `json:"servers"`
			}
			if err := json.Unmarshal([]byte(body), &st); err != nil {
				t.Fatalf("decode /api/status: %v\n%s", err, body)
			}
			for _, s := range st.Servers.List {
				if s.Endpoint == endpoint {
					found = true
				}
			}
			if found {
				break
			}
			lastErr = fmt.Errorf("%s not listed in %s", endpoint, body)
		}
		if !found {
			t.Fatalf("status page never listed the server: %v", lastErr)
		}

		code, ctype, body, err := get("/")
		if err != nil {
			t.Fatal(err)
		}
		if code != http.StatusOK || !strings.HasPrefix(ctype, "text/html") || !strings.Contains(strings.ToLower(body), "<html") {
			t.Fatalf("GET / = %d %q:\n%s", code, ctype, body)
		}
		srv.stop(t)
	})

	t.Run("StatusPortTaken", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		httpPort := ln.Addr().(*net.TCPAddr).Port
		port := freeUDPPort(t)
		cfgFile := writeConfig(t, fmt.Sprintf("port: %d\nhost: 127.0.0.1\ndashboard:\n  port: %d\n", port, httpPort))
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-c", cfgFile)
		cmd.Env = serverEnv(t.TempDir())
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err = cmd.Run()
		if ctx.Err() != nil {
			t.Fatalf("server did not exit with its status port taken:\n%s", stderr.String())
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
			t.Fatalf("exit = %v, want a non-zero status\n%s", err, stderr.String())
		}
		if out := stderr.String(); !strings.Contains(out, "status page") || !strings.Contains(out, "address already in use") {
			t.Fatalf("stderr does not say why:\n%s", out)
		}
	})
}
