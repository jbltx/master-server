// Package store defines the storage interface for pending challenges and
// registered game servers, and a registry of drivers implementing it.
package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jbltx/master-server/valve"
)

// Server is a registered game server.
type Server struct {
	Endpoint      valve.Endpoint
	Info          valve.ServerInfo
	LastHeartbeat time.Time
}

// Store persists pending challenges and registered game servers.
// Implementations are safe for concurrent use.
type Store interface {
	// PutChallenge records the challenge issued to ep, replacing any previous one.
	PutChallenge(ctx context.Context, ep valve.Endpoint, challenge int32) error
	// TakeChallenge returns and removes the pending challenge of ep.
	// found is false when there is none or it has expired.
	TakeChallenge(ctx context.Context, ep valve.Endpoint) (challenge int32, found bool, err error)
	// UpsertServer registers ep or refreshes its info and heartbeat time.
	// created is true when ep was not registered (or had expired).
	UpsertServer(ctx context.Context, ep valve.Endpoint, info valve.ServerInfo) (created bool, err error)
	// DeleteServer removes ep. deleted is false when it was not registered.
	DeleteServer(ctx context.Context, ep valve.Endpoint) (deleted bool, err error)
	// ListServers returns up to limit non-expired servers whose key is
	// strictly greater than after.Key(), in ascending key order, keeping
	// only those for which match returns true. A nil match keeps all.
	// match is called at most once per server, in ascending key order, on
	// the calling goroutine, so it may keep state between calls.
	ListServers(ctx context.Context, after valve.Endpoint, limit int, match func(Server) bool) ([]Server, error)
	// Close releases the store's resources.
	Close(ctx context.Context) error
}

// Options configures a driver.
type Options struct {
	HeartbeatExpiration time.Duration // a server not refreshed for this long is gone
	ChallengeExpiration time.Duration // a challenge not answered for this long is gone
	URL                 string        // driver-specific connection string
	Name                string        // driver-specific database name
}

// Driver opens a Store.
type Driver func(ctx context.Context, opts Options) (Store, error)

var (
	driversMu sync.RWMutex
	drivers   = map[string]Driver{}
)

// Register makes a driver available under name. It panics if name is empty,
// d is nil, or name is already registered.
func Register(name string, d Driver) {
	if name == "" {
		panic("store: Register with empty name")
	}
	if d == nil {
		panic("store: Register driver " + name + " is nil")
	}
	driversMu.Lock()
	defer driversMu.Unlock()
	if _, dup := drivers[name]; dup {
		panic("store: Register called twice for driver " + name)
	}
	drivers[name] = d
}

// Drivers returns the sorted names of the registered drivers.
func Drivers() []string {
	driversMu.RLock()
	defer driversMu.RUnlock()
	names := make([]string, 0, len(drivers))
	for n := range drivers {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Open validates opts and opens a Store with the driver registered under name.
func Open(ctx context.Context, name string, opts Options) (Store, error) {
	if opts.HeartbeatExpiration <= 0 {
		return nil, errors.New("store: heartbeat expiration must be positive")
	}
	if opts.ChallengeExpiration <= 0 {
		return nil, errors.New("store: challenge expiration must be positive")
	}
	driversMu.RLock()
	d, ok := drivers[name]
	driversMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("store: unknown driver %q (registered: %s)", name, strings.Join(Drivers(), ", "))
	}
	s, err := d(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", name, err)
	}
	return s, nil
}
