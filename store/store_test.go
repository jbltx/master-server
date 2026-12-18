package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func resetDrivers(t *testing.T) {
	t.Helper()
	driversMu.Lock()
	saved := drivers
	drivers = map[string]Driver{}
	driversMu.Unlock()
	t.Cleanup(func() {
		driversMu.Lock()
		drivers = saved
		driversMu.Unlock()
	})
}

type fakeStore struct{ Store }

func fakeDriver(_ context.Context, _ Options) (Store, error) { return fakeStore{}, nil }

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: expected panic", name)
		}
	}()
	f()
}

func TestRegisterAndDrivers(t *testing.T) {
	resetDrivers(t)
	Register("b", fakeDriver)
	Register("a", fakeDriver)
	if got := Drivers(); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("Drivers() = %v", got)
	}
	mustPanic(t, "duplicate", func() { Register("a", fakeDriver) })
	mustPanic(t, "empty", func() { Register("", fakeDriver) })
	mustPanic(t, "nil", func() { Register("c", nil) })
}

func TestOpen(t *testing.T) {
	resetDrivers(t)
	Register("fake", fakeDriver)
	Register("broken", func(context.Context, Options) (Store, error) { return nil, errors.New("boom") })
	ok := Options{HeartbeatExpiration: time.Second, ChallengeExpiration: time.Second}
	ctx := context.Background()

	if s, err := Open(ctx, "fake", ok); err != nil || s == nil {
		t.Fatalf("Open fake: %v, %v", s, err)
	}
	_, err := Open(ctx, "nope", ok)
	if err == nil || !strings.Contains(err.Error(), "broken, fake") {
		t.Fatalf("unknown driver error = %v", err)
	}
	if _, err := Open(ctx, "broken", ok); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("broken driver error = %v", err)
	}
	for _, o := range []Options{
		{HeartbeatExpiration: 0, ChallengeExpiration: time.Second},
		{HeartbeatExpiration: time.Second, ChallengeExpiration: -1},
	} {
		if _, err := Open(ctx, "fake", o); err == nil {
			t.Errorf("Open(%+v) succeeded", o)
		}
	}
}
