package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jbltx/master-server/config"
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
	opts.File = writeFile(t, "port: 4000\ndomain: example.org\nheartbeatexpiration: 60\nchallengeexpiration: 5\n")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 4000 || cfg.Domain != "example.org" || cfg.HeartbeatExpiration != 60 || cfg.ChallengeExpiration != 5 {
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
	opts.File = writeFile(t, "port: 4000\ndomain: file.org\n")
	t.Setenv("MASTERSERVER_DOMAIN", "env.org")
	t.Setenv("MASTERSERVER_PORT", "5000")
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Domain != "env.org" || cfg.Port != 5000 {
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
