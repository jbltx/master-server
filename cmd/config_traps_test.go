package cmd

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/jbltx/master-server/config"
)

// The file written on first run leaves the driver empty, so a database URL
// set later still selects mongo.
func TestFirstRunFileLeavesDriverEmpty(t *testing.T) {
	opts := testOptions(t)
	opts.Environ = []string{}
	if _, err := loadConfig(opts); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(opts.HomeDir, configDirName, configFileName))
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ Database map[string]any }
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if d, ok := m.Database["driver"]; !ok || d != "" {
		t.Fatalf("database.driver = %#v, want empty", d)
	}
	opts.Environ = []string{"MASTERSERVER_DATABASE_URL=mongodb://env:27017", "MASTERSERVER_DATABASE_NAME=db"}
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Database.EffectiveDriver(); got != config.DriverMongo {
		t.Fatalf("driver = %q, want mongo", got)
	}
}

func TestMemoryDriverWithURLWarns(t *testing.T) {
	const msg = "database.url is set but database.driver is memory"
	for _, tc := range []struct {
		name, file string
		env        []string
		want       bool
	}{
		{"memory and env url", "database:\n  driver: memory\n", []string{"MASTERSERVER_DATABASE_URL=mongodb://x"}, true},
		{"memory and file url", "database:\n  driver: Memory\n  url: mongodb://x\n", nil, true},
		{"memory without url", "database:\n  driver: memory\n", nil, false},
		{"mongo with url", "database:\n  driver: mongo\n  url: mongodb://x\n", nil, false},
		{"empty driver with url", "database:\n  url: mongodb://x\n", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := testOptions(t)
			var warn bytes.Buffer
			opts.Warn, opts.Environ = &warn, append([]string{}, tc.env...)
			opts.File = writeFile(t, tc.file)
			if _, err := loadConfig(opts); err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(warn.String(), msg); got != tc.want {
				t.Fatalf("warnings = %q, want warning %v", warn.String(), tc.want)
			}
		})
	}
}

func TestUnknownFileKeysWarn(t *testing.T) {
	opts := testOptions(t)
	var warn bytes.Buffer
	opts.Warn, opts.Environ = &warn, []string{}
	opts.File = writeFile(t, "Port: 4000\nprot: 1\ndomain: x\nratelimit:\n  Burst: 3\n  brust: 4\ndatabase:\n  drvier: mongo\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 4000 || cfg.RateLimit.Burst != 3 {
		t.Fatalf("got %+v", cfg)
	}
	lines := strings.Split(strings.TrimSpace(warn.String()), "\n")
	want := []string{"domain key is no longer used", "unknown key database.drvier", "unknown key prot", "unknown key ratelimit.brust"}
	if len(lines) != len(want) {
		t.Fatalf("warnings = %q", warn.String())
	}
	for i, w := range want {
		if !strings.Contains(lines[i], w) || !strings.Contains(lines[i], opts.File) {
			t.Errorf("line %d = %q, want %q and the file name", i, lines[i], w)
		}
	}
}

func TestUnknownEnvVarsWarn(t *testing.T) {
	opts := testOptions(t)
	var warn bytes.Buffer
	opts.Warn = &warn
	opts.File = writeFile(t, "port: 4000\n")
	opts.Environ = []string{"MASTERSERVER_PROT=1", "MASTERSERVER_PORT=5000", "MASTERSERVER_TEST_MONGO_URL=x", "MASTERSERVER_DATABASE_DRIVR=mongo", "OTHER=1"}
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 5000 {
		t.Fatalf("port = %d", cfg.Port)
	}
	want := "warning: unknown environment variable MASTERSERVER_DATABASE_DRIVR is ignored\nwarning: unknown environment variable MASTERSERVER_PROT is ignored\n"
	if warn.String() != want {
		t.Fatalf("warnings = %q, want %q", warn.String(), want)
	}
}

func TestFileOnlyLeavesEnvAndFlagOut(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 4000\n")
	opts.Environ = []string{"MASTERSERVER_HOST=10.0.0.9", "MASTERSERVER_PORT=5123"}
	opts.Port, opts.PortSet, opts.FileOnly = 6000, true, true
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 4000 || cfg.Host != config.NewDefaultConfig().Host {
		t.Fatalf("got %+v", cfg)
	}
	path := filepath.Join(t.TempDir(), "out.yaml")
	var out bytes.Buffer
	if _, err := saveSetup(cfg, path, overrideVarNames(opts.Environ), &out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "10.0.0.9") || strings.Contains(string(data), "5123") {
		t.Fatalf("saved file has environment values:\n%s", data)
	}
	for _, name := range []string{"MASTERSERVER_PORT", "MASTERSERVER_HOST"} {
		if !strings.Contains(out.String(), "Note: "+name+" is set in the environment and overrides the config file.") {
			t.Errorf("output %q lacks the note for %s", out.String(), name)
		}
	}
}

func TestRunRootInvalidOnlyFromEnv(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 4000\n")
	opts.Environ = []string{"MASTERSERVER_PORT=0"}
	cmd := &cobra.Command{}
	var errOut bytes.Buffer
	cmd.SetErr(&errOut)
	err := runRoot(cmd, opts, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "setup cannot fix it") {
		t.Fatalf("runRoot = %v", err)
	}
	if !strings.Contains(errOut.String(), "Invalid configuration: config: port must not be 0") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRootHelpPortFlag(t *testing.T) {
	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var line string
	for l := range strings.SplitSeq(out.String(), "\n") {
		if strings.Contains(l, "--port") {
			line = l
		}
	}
	if strings.Contains(line, "default") || !strings.Contains(line, "overrides MASTERSERVER_PORT and the config file") {
		t.Fatalf("port flag help = %q", line)
	}
}

// Cancelling the setup that the server starts by itself is an error: the
// server did not start.
func TestRunRootSetupCancelled(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 0\n")
	oldTerm, oldSetup := stdinIsTerminal, autoSetup
	t.Cleanup(func() { stdinIsTerminal, autoSetup = oldTerm, oldSetup })
	stdinIsTerminal = func() bool { return true }
	for _, tc := range []struct {
		saved   bool
		wantErr string
	}{
		{false, "setup cancelled; the configuration is still invalid"},
		{true, ""},
	} {
		autoSetup = func(config.Config, string, []string, io.Writer) (bool, error) { return tc.saved, nil }
		cmd := &cobra.Command{}
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		err := runRoot(cmd, opts, slog.New(slog.DiscardHandler))
		if tc.wantErr == "" {
			if err != nil || !strings.Contains(out.String(), "Start master-server again to use it.") {
				t.Fatalf("saved: runRoot = %v, output %q", err, out.String())
			}
			continue
		}
		if err == nil || err.Error() != tc.wantErr {
			t.Fatalf("cancelled: runRoot = %v", err)
		}
	}
}
