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
		{"empty host", func(c *Config) { c.Host = "" }, "host"},
		{"hostname host", func(c *Config) { c.Host = "localhost" }, "host"},
		{"ipv6 host", func(c *Config) { c.Host = "::1" }, "IPv4"},
		{"mapped ipv6 host", func(c *Config) { c.Host = "::ffff:127.0.0.1" }, "IPv4"},
		{"host with port", func(c *Config) { c.Host = "127.0.0.1:27010" }, "host"},
		{"loopback host", func(c *Config) { c.Host = "127.0.0.1" }, ""},
		{"pagesize 0", func(c *Config) { c.PageSize = 0 }, "pagesize"},
		{"pagesize 232", func(c *Config) { c.PageSize = 232 }, "pagesize"},
		{"pagesize 1", func(c *Config) { c.PageSize = 1 }, ""},
		{"pagesize 231", func(c *Config) { c.PageSize = 231 }, ""},
		{"negative rate", func(c *Config) { c.RateLimit.PerSecond = -1 }, "ratelimit.persecond"},
		{"negative burst", func(c *Config) { c.RateLimit.Burst = -1 }, "ratelimit.burst"},
		{"zero burst with a rate", func(c *Config) { c.RateLimit.Burst = 0 }, "ratelimit.burst must be at least 1 when ratelimit.persecond is set, got 0"},
		{"burst 1 with a rate", func(c *Config) { c.RateLimit.Burst = 1 }, ""},
		{"zero burst without a rate", func(c *Config) { c.RateLimit = RateLimitConfig{PerSecond: 0, Burst: 0, Global: 5000} }, ""},
		{"negative burst without a rate", func(c *Config) { c.RateLimit = RateLimitConfig{Burst: -1} }, "must not be negative"},
		{"negative global", func(c *Config) { c.RateLimit.Global = -0.5 }, "ratelimit.global"},
		{"limits off", func(c *Config) { c.RateLimit = RateLimitConfig{} }, ""},
		{"dashboard off ignores host", func(c *Config) { c.Dashboard = DashboardConfig{Port: 0, Host: "nope"} }, ""},
		{"dashboard bad host", func(c *Config) { c.Dashboard = DashboardConfig{Port: 3000, Host: "localhost"} }, "dashboard.host"},
		{"dashboard empty host", func(c *Config) { c.Dashboard = DashboardConfig{Port: 3000} }, "dashboard.host"},
		{"dashboard ipv6", func(c *Config) { c.Dashboard = DashboardConfig{Port: 3000, Host: "::1"} }, ""},
		{"dashboard same port as udp", func(c *Config) { c.Dashboard = DashboardConfig{Port: c.Port, Host: "0.0.0.0"} }, ""},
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

func TestDefaults(t *testing.T) {
	cfg := NewDefaultConfig()
	want := Config{
		Port: 27010, Host: "0.0.0.0", HeartbeatExpiration: 600, ChallengeExpiration: 30, PageSize: 231,
		RateLimit: RateLimitConfig{PerSecond: 10, Burst: 60, Global: 5000},
		Dashboard: DashboardConfig{Port: 0, Host: "127.0.0.1"},
		Database:  DatabaseConfig{Driver: DriverMemory},
	}
	if cfg != want {
		t.Fatalf("NewDefaultConfig() = %+v, want %+v", cfg, want)
	}
}
