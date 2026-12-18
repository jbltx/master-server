// Package config holds the master server configuration.
package config

import (
	"errors"
	"fmt"
	"strings"
)

// Legacy MongoDB collection names and server list page size.
const (
	ServersCollectionName    string = "game-servers"
	ChallengesCollectionName string = "challenges"
	ServerListMaxCount       int64  = 25
)

// Storage driver names accepted in DatabaseConfig.Driver.
const (
	DriverMemory = "memory"
	DriverMongo  = "mongo"
)

// DatabaseConfig is the configuration data structure for the database
type DatabaseConfig struct {
	Driver string
	URL    string
	Name   string
}

// EffectiveDriver returns the lower-cased, trimmed Driver. When Driver is
// empty it returns DriverMongo if URL is set, and DriverMemory otherwise.
func (c DatabaseConfig) EffectiveDriver() string {
	d := strings.ToLower(strings.TrimSpace(c.Driver))
	if d != "" {
		return d
	}
	if c.URL != "" {
		return DriverMongo
	}
	return DriverMemory
}

// DashboardConfig is the configuration data structure for the dashboard
type DashboardConfig struct {
	Port uint16
}

// Config is the main configuration data structure
type Config struct {
	Port                uint16
	Domain              string
	HeartbeatExpiration int32
	ChallengeExpiration int32
	Dashboard           DashboardConfig
	Database            DatabaseConfig
}

// Validate returns an error describing the first invalid value in cfg, or nil.
func (cfg *Config) Validate() error {
	if cfg.Port == 0 {
		return errors.New("config: port must not be 0")
	}
	if cfg.Domain == "" {
		return errors.New("config: domain must not be empty")
	}
	if cfg.HeartbeatExpiration <= 0 {
		return fmt.Errorf("config: heartbeat expiration must be positive, got %d", cfg.HeartbeatExpiration)
	}
	if cfg.ChallengeExpiration <= 0 {
		return fmt.Errorf("config: challenge expiration must be positive, got %d", cfg.ChallengeExpiration)
	}
	switch d := cfg.Database.EffectiveDriver(); d {
	case DriverMemory:
	case DriverMongo:
		if cfg.Database.URL == "" || cfg.Database.Name == "" {
			return errors.New("config: the mongo driver requires both a database URL and a database name")
		}
	default:
		return fmt.Errorf("config: unknown database driver %q (want %q or %q)", d, DriverMemory, DriverMongo)
	}
	return nil
}

// IsValid reports whether Validate returns nil.
func (cfg *Config) IsValid() bool {
	return cfg.Validate() == nil
}
