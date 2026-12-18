package config

import "github.com/jbltx/master-server/server"

// NewDefaultConfig creates an instance of Config with default values
func NewDefaultConfig() Config {
	return Config{
		Port:                27010,
		Host:                "0.0.0.0",
		HeartbeatExpiration: 600,
		ChallengeExpiration: 30,
		PageSize:            server.DefaultPageSize,
		RateLimit: RateLimitConfig{
			PerSecond: server.DefaultRateLimit,
			Burst:     server.DefaultRateBurst,
			Global:    server.DefaultGlobalRateLimit,
		},
		Database: DatabaseConfig{
			Driver: DriverMemory,
		},
		Dashboard: DashboardConfig{
			Port: 0,
			Host: "127.0.0.1",
		},
	}
}
