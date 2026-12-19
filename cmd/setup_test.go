package cmd

import (
	"testing"

	"github.com/jbltx/master-server/config"
)

func TestApplySetupMemory(t *testing.T) {
	cfg := config.NewDefaultConfig()
	cfg.HeartbeatExpiration = 0
	cfg.ChallengeExpiration = -3
	cfg.Database.URL = "mongodb://old"
	got, err := applySetup(cfg, setupAnswers{Port: "28000", Host: " 127.0.0.1 ", StatusPort: " 3000 ", Driver: config.DriverMemory})
	if err != nil {
		t.Fatal(err)
	}
	def := config.NewDefaultConfig()
	if got.Port != 28000 || got.Host != "127.0.0.1" || got.Dashboard != (config.DashboardConfig{Port: 3000, Host: "127.0.0.1"}) || got.HeartbeatExpiration != def.HeartbeatExpiration || got.ChallengeExpiration != def.ChallengeExpiration {
		t.Fatalf("got %+v", got)
	}
	if got.Database.EffectiveDriver() != config.DriverMemory {
		t.Fatalf("driver = %q", got.Database.EffectiveDriver())
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySetupMongo(t *testing.T) {
	got, err := applySetup(config.NewDefaultConfig(), setupAnswers{Port: "27010", Host: "0.0.0.0", StatusPort: "0", Driver: config.DriverMongo, DatabaseURL: "mongodb://x", DatabaseName: "db"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Database != (config.DatabaseConfig{Driver: config.DriverMongo, URL: "mongodb://x", Name: "db"}) {
		t.Fatalf("got %+v", got.Database)
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestApplySetupBadPort(t *testing.T) {
	for _, p := range []string{"", "0", "65536", "abc"} {
		if _, err := applySetup(config.NewDefaultConfig(), setupAnswers{Port: p, Host: "0.0.0.0", StatusPort: "0", Driver: config.DriverMemory}); err == nil {
			t.Errorf("port %q accepted", p)
		}
	}
}

func TestSetupDefaults(t *testing.T) {
	cfg := config.Config{Database: config.DatabaseConfig{URL: "mongodb://x", Name: "db"}}
	a := setupDefaults(cfg)
	if a.Port != "27010" || a.Host != "0.0.0.0" || a.StatusPort != "0" || a.Driver != config.DriverMongo || a.DatabaseURL != "mongodb://x" || a.DatabaseName != "db" {
		t.Fatalf("got %+v", a)
	}
	if a := setupDefaults(config.Config{Database: config.DatabaseConfig{Driver: "redis"}}); a.Driver != config.DriverMemory {
		t.Fatalf("unknown driver default = %q", a.Driver)
	}
}

func TestFixValues(t *testing.T) {
	cfg := config.Config{HeartbeatExpiration: 5, ChallengeExpiration: 0}
	got := fixValues(cfg)
	if got.HeartbeatExpiration != 5 || got.ChallengeExpiration != config.NewDefaultConfig().ChallengeExpiration {
		t.Fatalf("got %+v", got)
	}
	for _, tc := range []struct {
		in, want config.RateLimitConfig
	}{
		{config.RateLimitConfig{PerSecond: 2, Burst: 0}, config.RateLimitConfig{PerSecond: 2, Burst: config.NewDefaultConfig().RateLimit.Burst}},
		{config.RateLimitConfig{PerSecond: 2, Burst: 1}, config.RateLimitConfig{PerSecond: 2, Burst: 1}},
		{config.RateLimitConfig{PerSecond: 0, Burst: 0}, config.RateLimitConfig{PerSecond: 0, Burst: 0}},
	} {
		if got := fixValues(config.Config{RateLimit: tc.in}).RateLimit; got != tc.want {
			t.Errorf("fixValues(%+v) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestApplySetupBadHost(t *testing.T) {
	for _, h := range []string{"", "localhost", "::1", "example.org", "1.2.3"} {
		if _, err := applySetup(config.NewDefaultConfig(), setupAnswers{Port: "27010", Host: h, StatusPort: "0", Driver: config.DriverMemory}); err == nil {
			t.Errorf("host %q accepted", h)
		}
	}
}

func TestApplySetupStatusPort(t *testing.T) {
	for _, p := range []string{"", "-1", "65536", "abc"} {
		if _, err := applySetup(config.NewDefaultConfig(), setupAnswers{Port: "27010", Host: "0.0.0.0", StatusPort: p, Driver: config.DriverMemory}); err == nil {
			t.Errorf("status port %q accepted", p)
		}
	}
	for _, p := range []string{"0", "65535"} {
		got, err := applySetup(config.NewDefaultConfig(), setupAnswers{Port: "27010", Host: "0.0.0.0", StatusPort: p, Driver: config.DriverMemory})
		if err != nil {
			t.Errorf("status port %q: %v", p, err)
			continue
		}
		if err := got.Validate(); err != nil {
			t.Errorf("status port %q: %v", p, err)
		}
	}
	// A config whose dashboard host was emptied gets the loopback default
	// when the page is turned on.
	cfg := config.NewDefaultConfig()
	cfg.Dashboard.Host = ""
	got, err := applySetup(cfg, setupAnswers{Port: "27010", Host: "0.0.0.0", StatusPort: "3000", Driver: config.DriverMemory})
	if err != nil || got.Dashboard.Host != "127.0.0.1" {
		t.Fatalf("got %+v, %v", got.Dashboard, err)
	}
}

func TestSetupDefaultsKeepsValues(t *testing.T) {
	cfg := config.NewDefaultConfig()
	cfg.Host = "10.1.2.3"
	cfg.Dashboard.Port = 8080
	a := setupDefaults(cfg)
	if a.Host != "10.1.2.3" || a.StatusPort != "8080" {
		t.Fatalf("got %+v", a)
	}
}
