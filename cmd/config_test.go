package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jbltx/master-server/config"
	"github.com/jbltx/master-server/server"
)

func testOptions(t *testing.T) loadOptions {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return loadOptions{HomeDir: home, ExeDir: t.TempDir()}
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadConfigFirstRunWritesDefault(t *testing.T) {
	opts := testOptions(t)
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if cfg != config.NewDefaultConfig() {
		t.Fatalf("got %+v, want defaults", cfg)
	}
	dir := filepath.Join(opts.HomeDir, ".master-server")
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, "config.yaml"), 0o600)

	// A second load reads the written file and gets the same config.
	again, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if again != cfg {
		t.Fatalf("reloaded %+v, want %+v", again, cfg)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %v, want %v", path, got, want)
	}
}

func TestLoadConfigMissingFileFlag(t *testing.T) {
	opts := testOptions(t)
	opts.File = filepath.Join(t.TempDir(), "nope.yaml")
	if _, err := loadConfig(opts); err == nil {
		t.Fatal("want an error for a missing -c file")
	}
	if _, err := os.Stat(filepath.Join(opts.HomeDir, ".master-server")); !os.IsNotExist(err) {
		t.Fatalf("home config dir created: %v", err)
	}
}

func TestLoadConfigFileFlag(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 4000\nhost: 127.0.0.1\nheartbeatexpiration: 60\nchallengeexpiration: 5\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 4000 || cfg.Host != "127.0.0.1" || cfg.HeartbeatExpiration != 60 || cfg.ChallengeExpiration != 5 {
		t.Fatalf("got %+v", cfg)
	}
	if cfg.Database.EffectiveDriver() != config.DriverMemory {
		t.Fatalf("driver = %q", cfg.Database.EffectiveDriver())
	}
	if _, err := os.Stat(filepath.Join(opts.HomeDir, ".master-server")); !os.IsNotExist(err) {
		t.Fatalf("home config dir created: %v", err)
	}
}

func TestLoadConfigExeDirFile(t *testing.T) {
	opts := testOptions(t)
	if err := os.WriteFile(filepath.Join(opts.ExeDir, "config.yaml"), []byte("port: 4100\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 4100 {
		t.Fatalf("port = %d, want 4100", cfg.Port)
	}
}

func TestLoadConfigLegacyMongo(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 27010\ndomain: localhost\nheartbeatexpiration: 600\nchallengeexpiration: 30\ndatabase:\n  url: mongodb://db:27017\n  name: master\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Database.EffectiveDriver(); got != config.DriverMongo {
		t.Fatalf("driver = %q, want mongo", got)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigEnvOverridesFile(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 4000\nhost: 10.0.0.1\n")
	t.Setenv("MASTERSERVER_HOST", "10.0.0.2")
	t.Setenv("MASTERSERVER_PORT", "5000")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "10.0.0.2" || cfg.Port != 5000 {
		t.Fatalf("got %+v", cfg)
	}
}

func TestLoadConfigEnvWithoutFile(t *testing.T) {
	opts := testOptions(t)
	t.Setenv("MASTERSERVER_DATABASE_DRIVER", "mongo")
	t.Setenv("MASTERSERVER_DATABASE_URL", "mongodb://env:27017")
	t.Setenv("MASTERSERVER_DATABASE_NAME", "envdb")
	t.Setenv("MASTERSERVER_HEARTBEATEXPIRATION", "42")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.URL != "mongodb://env:27017" || cfg.Database.Name != "envdb" || cfg.Database.EffectiveDriver() != config.DriverMongo || cfg.HeartbeatExpiration != 42 {
		t.Fatalf("got %+v", cfg)
	}
}

func TestLoadConfigPortFlagWins(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 4000\n")
	t.Setenv("MASTERSERVER_PORT", "5000")
	opts.Port, opts.PortSet = 6000, true
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 6000 {
		t.Fatalf("port = %d, want 6000", cfg.Port)
	}
}

func TestLoadConfigInvalid(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "database:\n  driver: mongo\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "mongo") {
		t.Fatalf("Validate() = %v, want a mongo error", err)
	}
}

func TestWriteConfigFileFixesMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("port: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeConfigFile(p, config.NewDefaultConfig(), false); err != nil {
		t.Fatal(err)
	}
	assertMode(t, p, 0o600)
}

func TestLoadConfigOldDomainKeyIgnored(t *testing.T) {
	opts := testOptions(t)
	var warn bytes.Buffer
	opts.Warn = &warn
	opts.File = writeFile(t, "port: 27010\ndomain: 192.0.2.7\nheartbeatexpiration: 600\nchallengeexpiration: 30\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "0.0.0.0" {
		t.Fatalf("host = %q, want the default, not the old domain", cfg.Host)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(warn.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "domain") || !strings.Contains(lines[0], "host") {
		t.Fatalf("warnings = %q, want one line about domain and host", warn.String())
	}
}

func TestLoadConfigNoDomainNoWarning(t *testing.T) {
	opts := testOptions(t)
	var warn bytes.Buffer
	opts.Warn = &warn
	opts.File = writeFile(t, "port: 27010\n")
	if _, err := loadConfig(opts); err != nil {
		t.Fatal(err)
	}
	if warn.Len() != 0 {
		t.Fatalf("unexpected warning %q", warn.String())
	}
}

// A file written before the host, pagesize, ratelimit and dashboard.host
// keys existed gets their defaults, and its dashboard.port 3000 turns the
// status page on at 127.0.0.1.
func TestLoadConfigOldFileGetsNewDefaults(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "port: 27010\ndomain: localhost\nheartbeatexpiration: 600\nchallengeexpiration: 30\ndashboard:\n  port: 3000\ndatabase:\n  driver: memory\n  url: \"\"\n  name: \"\"\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	want := config.NewDefaultConfig()
	want.Dashboard.Port = 3000
	if cfg != want {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigNewKeysFromFile(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "pagesize: 50\nratelimit:\n  persecond: 2.5\n  burst: 7\n  global: 0\ndashboard:\n  port: 8080\n  host: \"::1\"\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PageSize != 50 || cfg.RateLimit != (config.RateLimitConfig{PerSecond: 2.5, Burst: 7, Global: 0}) || cfg.Dashboard != (config.DashboardConfig{Port: 8080, Host: "::1"}) {
		t.Fatalf("got %+v", cfg)
	}
}

func TestLoadConfigEnvNewKeys(t *testing.T) {
	opts := testOptions(t)
	opts.File = writeFile(t, "pagesize: 50\nratelimit:\n  persecond: 3\n  burst: 4\n  global: 100\n")
	t.Setenv("MASTERSERVER_HOST", "127.0.0.1")
	t.Setenv("MASTERSERVER_PAGESIZE", "12")
	t.Setenv("MASTERSERVER_RATELIMIT_PERSECOND", "0")
	t.Setenv("MASTERSERVER_RATELIMIT_BURST", "0")
	t.Setenv("MASTERSERVER_RATELIMIT_GLOBAL", "0")
	t.Setenv("MASTERSERVER_DASHBOARD_PORT", "9000")
	t.Setenv("MASTERSERVER_DASHBOARD_HOST", "0.0.0.0")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "127.0.0.1" || cfg.PageSize != 12 || cfg.RateLimit != (config.RateLimitConfig{}) || cfg.Dashboard != (config.DashboardConfig{Port: 9000, Host: "0.0.0.0"}) {
		t.Fatalf("got %+v", cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigEnvNewKeysWithoutFile(t *testing.T) {
	opts := testOptions(t)
	t.Setenv("MASTERSERVER_RATELIMIT_GLOBAL", "0")
	t.Setenv("MASTERSERVER_PAGESIZE", "1")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RateLimit.Global != 0 || cfg.PageSize != 1 || cfg.RateLimit.PerSecond != server.DefaultRateLimit {
		t.Fatalf("got %+v", cfg)
	}
}

func TestDefaultConfigFileContents(t *testing.T) {
	opts := testOptions(t)
	if _, err := loadConfig(opts); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(opts.HomeDir, ".master-server", "config.yaml")
	assertMode(t, p, 0o600)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("default config.yaml:\n%s", data)
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"port", "host", "heartbeatexpiration", "challengeexpiration", "pagesize", "ratelimit", "dashboard", "database"} {
		if _, ok := m[k]; !ok {
			t.Errorf("key %q missing from the written file", k)
		}
	}
	if _, ok := m["domain"]; ok {
		t.Error("the written file still has domain")
	}
	sub := func(k string) map[string]any {
		v, _ := m[k].(map[string]any)
		return v
	}
	for _, k := range []string{"persecond", "burst", "global"} {
		if _, ok := sub("ratelimit")[k]; !ok {
			t.Errorf("key ratelimit.%s missing", k)
		}
	}
	for _, k := range []string{"port", "host"} {
		if _, ok := sub("dashboard")[k]; !ok {
			t.Errorf("key dashboard.%s missing", k)
		}
	}
}

// config.NewDefaultConfig takes its limits from the server constants; this
// fails if either side drifts.
func TestDefaultsMatchServer(t *testing.T) {
	def := config.NewDefaultConfig()
	if def.PageSize != server.DefaultPageSize || def.RateLimit.PerSecond != server.DefaultRateLimit ||
		def.RateLimit.Burst != server.DefaultRateBurst || def.RateLimit.Global != server.DefaultGlobalRateLimit {
		t.Fatalf("defaults %+v differ from the server constants", def)
	}
}

func TestRunBothCancelsTheOther(t *testing.T) {
	boom := errors.New("boom")
	otherDone := make(chan struct{})
	err := runBoth(context.Background(),
		func(ctx context.Context) error {
			<-ctx.Done()
			close(otherDone)
			return nil
		},
		func(context.Context) error { return boom },
	)
	if !errors.Is(err, boom) {
		t.Fatalf("runBoth = %v, want boom", err)
	}
	select {
	case <-otherDone:
	default:
		t.Fatal("runBoth returned before the other function did")
	}
}

func TestRunBothStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	wait := func(ctx context.Context) error { <-ctx.Done(); return nil }
	if err := runBoth(ctx, wait, wait); err != nil {
		t.Fatalf("runBoth = %v, want nil", err)
	}
}
