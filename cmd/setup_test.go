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
	got, err := applySetup(cfg, setupAnswers{Port: "28000", Domain: " example.org ", Driver: config.DriverMemory})
	if err != nil {
		t.Fatal(err)
	}
	def := config.NewDefaultConfig()
	if got.Port != 28000 || got.Domain != "example.org" || got.HeartbeatExpiration != def.HeartbeatExpiration || got.ChallengeExpiration != def.ChallengeExpiration {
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
	got, err := applySetup(config.NewDefaultConfig(), setupAnswers{Port: "27010", Domain: "d", Driver: config.DriverMongo, DatabaseURL: "mongodb://x", DatabaseName: "db"})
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
		if _, err := applySetup(config.NewDefaultConfig(), setupAnswers{Port: p, Domain: "d", Driver: config.DriverMemory}); err == nil {
			t.Errorf("port %q accepted", p)
		}
	}
}

func TestSetupDefaults(t *testing.T) {
	cfg := config.Config{Database: config.DatabaseConfig{URL: "mongodb://x", Name: "db"}}
	a := setupDefaults(cfg)
	if a.Port != "27010" || a.Domain != "localhost" || a.Driver != config.DriverMongo || a.DatabaseURL != "mongodb://x" || a.DatabaseName != "db" {
		t.Fatalf("got %+v", a)
	}
	if a := setupDefaults(config.Config{Database: config.DatabaseConfig{Driver: "redis"}}); a.Driver != config.DriverMemory {
		t.Fatalf("unknown driver default = %q", a.Driver)
	}
}

func TestFixExpirations(t *testing.T) {
	cfg := config.Config{HeartbeatExpiration: 5, ChallengeExpiration: 0}
	got := fixExpirations(cfg)
	if got.HeartbeatExpiration != 5 || got.ChallengeExpiration != config.NewDefaultConfig().ChallengeExpiration {
		t.Fatalf("got %+v", got)
	}
}
