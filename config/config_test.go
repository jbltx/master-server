package config

import (
	"strings"
	"testing"
)

func TestEffectiveDriver(t *testing.T) {
	tests := []struct {
		cfg  DatabaseConfig
		want string
	}{
		{DatabaseConfig{}, DriverMemory},
		{DatabaseConfig{URL: "mongodb://x"}, DriverMongo},
		{DatabaseConfig{Driver: " Memory ", URL: "mongodb://x"}, DriverMemory},
		{DatabaseConfig{Driver: "MONGO"}, DriverMongo},
		{DatabaseConfig{Driver: "  "}, DriverMemory},
		{DatabaseConfig{Driver: "Redis"}, "redis"},
	}
	for _, tt := range tests {
		if got := tt.cfg.EffectiveDriver(); got != tt.want {
			t.Errorf("%+v.EffectiveDriver() = %q, want %q", tt.cfg, got, tt.want)
		}
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{"default", func(*Config) {}, ""},
		{"port 0", func(c *Config) { c.Port = 0 }, "port"},
		{"empty domain", func(c *Config) { c.Domain = "" }, "domain"},
		{"zero heartbeat", func(c *Config) { c.HeartbeatExpiration = 0 }, "heartbeat"},
		{"negative challenge", func(c *Config) { c.ChallengeExpiration = -1 }, "challenge"},
		{"unknown driver", func(c *Config) { c.Database.Driver = "redis" }, "unknown database driver"},
		{"mongo without url", func(c *Config) { c.Database = DatabaseConfig{Driver: "mongo", Name: "db"} }, "mongo"},
		{"mongo without name", func(c *Config) { c.Database = DatabaseConfig{Driver: "mongo", URL: "mongodb://x"} }, "mongo"},
		{"legacy mongo without name", func(c *Config) { c.Database = DatabaseConfig{URL: "mongodb://x"} }, "mongo"},
		{"mongo ok", func(c *Config) { c.Database = DatabaseConfig{Driver: "Mongo", URL: "mongodb://x", Name: "db"} }, ""},
		{"legacy mongo ok", func(c *Config) { c.Database = DatabaseConfig{URL: "mongodb://x", Name: "db"} }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewDefaultConfig()
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantErr == "" {
				if err != nil || !cfg.IsValid() {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || cfg.IsValid() {
				t.Fatalf("Validate() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}
