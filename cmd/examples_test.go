package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/jbltx/master-server/config"
)

const exampleConfigPath = "../examples/config.yaml"

// TestExampleConfigIsDefault checks that examples/config.yaml loads, is
// valid, and holds exactly the defaults.
func TestExampleConfigIsDefault(t *testing.T) {
	opts := testOptions(t)
	opts.File = exampleConfigPath
	cfg, err := loadConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("example config invalid: %v", err)
	}
	if want := config.NewDefaultConfig(); cfg != want {
		t.Fatalf("example config = %+v, want defaults %+v", cfg, want)
	}
	if _, err := os.Stat(filepath.Join(opts.HomeDir, configDirName)); !os.IsNotExist(err) {
		t.Fatalf("home config dir created: %v", err)
	}
}

// TestExampleConfigHasEveryKey checks that examples/config.yaml has the same
// keys as the file writeConfigFile writes.
func TestExampleConfigHasEveryKey(t *testing.T) {
	data, err := os.ReadFile(exampleConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	got := yamlKeys(t, data)

	written := filepath.Join(t.TempDir(), configFileName)
	if err := writeConfigFile(written, config.NewDefaultConfig(), false); err != nil {
		t.Fatal(err)
	}
	def, err := os.ReadFile(written)
	if err != nil {
		t.Fatal(err)
	}
	want := yamlKeys(t, def)

	if !slices.Equal(got, want) {
		t.Fatalf("example keys = %v, want %v", got, want)
	}
}

// yamlKeys returns the sorted dotted paths of the leaf keys in a YAML mapping.
func yamlKeys(t *testing.T, data []byte) []string {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	var keys []string
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for k, v := range m {
			if sub, ok := v.(map[string]any); ok {
				walk(prefix+k+".", sub)
				continue
			}
			keys = append(keys, prefix+k)
		}
	}
	walk("", m)
	slices.Sort(keys)
	return keys
}
