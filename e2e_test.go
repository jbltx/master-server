package main

import (
	"bytes"
	"context"
	"errors"
	"net"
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
	cmd.Env = append(os.Environ(), "HOME="+home)
	for i, kv := range cmd.Env {
		if strings.HasPrefix(kv, "MASTERSERVER_") {
			cmd.Env[i] = "IGNORED_" + kv
		}
	}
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
		cfg := "port: 1\ndomain: localhost\nheartbeatexpiration: 600\nchallengeexpiration: 30\ndatabase:\n  driver: memory\n"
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
}
