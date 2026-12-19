// Package config holds the master server configuration.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/jbltx/master-server/server"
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

// DashboardConfig configures the read-only HTTP status page.
type DashboardConfig struct {
	Port uint16 // TCP port; 0 turns the page off
	Host string // IP address literal to listen on
}

// RateLimitConfig limits the datagrams the UDP server accepts. A rate of 0
// turns that limit off.
type RateLimitConfig struct {
	PerSecond float64 // datagrams per second from one IPv4 address
	Burst     int     // datagrams one address may send at once
	Global    float64 // datagrams per second from all senders together
}

// Config is the main configuration data structure
type Config struct {
	Port                uint16
	Host                string // IPv4 address literal the UDP server listens on
	HeartbeatExpiration int32
	ChallengeExpiration int32
	PageSize            int // servers per list reply, 1 to server.MaxPageSize
	RateLimit           RateLimitConfig
	Dashboard           DashboardConfig
	Database            DatabaseConfig
}

// ValidateIPv4 returns an error unless s is an IPv4 address literal.
func ValidateIPv4(s string) error {
	if s == "" {
		return errors.New("must not be empty")
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return fmt.Errorf("%q is not an IP address literal (hostnames are not accepted)", s)
	}
	if !a.Is4() {
		return fmt.Errorf("%q is not an IPv4 address; the server is IPv4 only", s)
	}
	return nil
}

// Validate returns an error describing the first invalid value in cfg, or nil.
func (cfg *Config) Validate() error {
	if cfg.Port == 0 {
		return errors.New("config: port must not be 0")
	}
	if err := ValidateIPv4(cfg.Host); err != nil {
		return fmt.Errorf("config: host %w", err)
	}
	if cfg.HeartbeatExpiration <= 0 {
		return fmt.Errorf("config: heartbeat expiration must be positive, got %d", cfg.HeartbeatExpiration)
	}
	if cfg.ChallengeExpiration <= 0 {
		return fmt.Errorf("config: challenge expiration must be positive, got %d", cfg.ChallengeExpiration)
	}
	if cfg.PageSize < 1 || cfg.PageSize > server.MaxPageSize {
		return fmt.Errorf("config: pagesize must be between 1 and %d, got %d", server.MaxPageSize, cfg.PageSize)
	}
	if cfg.RateLimit.PerSecond < 0 {
		return fmt.Errorf("config: ratelimit.persecond must not be negative, got %v", cfg.RateLimit.PerSecond)
	}
	if cfg.RateLimit.Burst < 0 {
		return fmt.Errorf("config: ratelimit.burst must not be negative, got %d", cfg.RateLimit.Burst)
	}
	if cfg.RateLimit.PerSecond > 0 && cfg.RateLimit.Burst < 1 {
		return fmt.Errorf("config: ratelimit.burst must be at least 1 when ratelimit.persecond is set, got %d", cfg.RateLimit.Burst)
	}
	if cfg.RateLimit.Global < 0 {
		return fmt.Errorf("config: ratelimit.global must not be negative, got %v", cfg.RateLimit.Global)
	}
	if cfg.Dashboard.Port != 0 {
		if _, err := netip.ParseAddr(cfg.Dashboard.Host); err != nil {
			return fmt.Errorf("config: dashboard.host must be an IP address literal, got %q", cfg.Dashboard.Host)
		}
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
