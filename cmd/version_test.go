package cmd

import "testing"

func TestVersionBuildVersionOverride(t *testing.T) {
	old := buildVersion
	t.Cleanup(func() { buildVersion = old })
	buildVersion = "1.2.3-test"
	if got := version(); got != "1.2.3-test" {
		t.Fatalf("version() = %q, want %q", got, "1.2.3-test")
	}
}

func TestVersionWithoutOverride(t *testing.T) {
	old := buildVersion
	t.Cleanup(func() { buildVersion = old })
	buildVersion = ""
	// Test binaries carry no module version, so the build info gives "dev".
	if got := version(); got != "dev" {
		t.Fatalf("version() = %q, want %q", got, "dev")
	}
}
