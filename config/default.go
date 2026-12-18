package config

// NewDefaultConfig creates an instance of Config with default values
func NewDefaultConfig() Config {
	return Config{
		Port:                27010,
		Domain:              "localhost",
		HeartbeatExpiration: 600,
		ChallengeExpiration: 30,
		Database: DatabaseConfig{
			Driver: DriverMemory,
		},
		Dashboard: DashboardConfig{
			Port: 3000,
		},
	}
}
