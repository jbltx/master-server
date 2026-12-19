package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"

	"github.com/jbltx/master-server/config"
)

const (
	configDirName  = ".master-server"
	configFileName = "config.yaml"
	envPrefix      = "MASTERSERVER"
)

// loadOptions are the inputs of loadConfig.
type loadOptions struct {
	File    string    // the -c flag; empty when not given
	Port    uint16    // the -p flag value
	PortSet bool      // whether -p was given
	HomeDir string    // user home directory; empty when unknown
	ExeDir  string    // directory of the executable; empty when unknown
	Warn    io.Writer // receives non-fatal warnings; nil discards them
	Environ []string  // environment as KEY=value; nil means os.Environ()
	// FileOnly leaves the environment and the -p flag out, so the result
	// holds only the config file and the defaults. Setup uses it.
	FileOnly bool
}

// configKeys are the keys loadConfig reads, in the order of the file.
var configKeys = []string{
	"port", "host", "heartbeatexpiration", "challengeexpiration", "pagesize",
	"ratelimit.persecond", "ratelimit.burst", "ratelimit.global",
	"dashboard.port", "dashboard.host",
	"database.driver", "database.url", "database.name",
}

// envVarName returns the MASTERSERVER_* variable of a config key.
func envVarName(key string) string {
	return envPrefix + "_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
}

// environ returns opts.Environ, or os.Environ() when it is nil.
func (opts loadOptions) environ() []string {
	if opts.Environ == nil {
		return os.Environ()
	}
	return opts.Environ
}

// envOverrides returns the known MASTERSERVER_* variables set to a
// non-empty value in the environment, as config key to value.
func envOverrides(environ []string) map[string]string {
	vars := map[string]string{}
	for _, kv := range environ {
		name, val, _ := strings.Cut(kv, "=")
		vars[name] = val
	}
	out := map[string]string{}
	for _, k := range configKeys {
		if val := vars[envVarName(k)]; val != "" {
			out[k] = val
		}
	}
	return out
}

// overrideVarNames returns the names of the known MASTERSERVER_* variables
// set in environ, in the order of configKeys.
func overrideVarNames(environ []string) []string {
	set := envOverrides(environ)
	var names []string
	for _, k := range configKeys {
		if _, ok := set[k]; ok {
			names = append(names, envVarName(k))
		}
	}
	return names
}

// unknownEnvVars returns the MASTERSERVER_* variables in environ that match
// no config key, sorted. MASTERSERVER_TEST_* variables are left out.
func unknownEnvVars(environ []string) []string {
	known := map[string]bool{}
	for _, k := range configKeys {
		known[envVarName(k)] = true
	}
	var out []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, envPrefix+"_") || strings.HasPrefix(name, envPrefix+"_TEST_") || known[name] {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// unknownFileKeys returns the keys of the YAML file at path, nested keys
// joined with dots and lower-cased, that are neither config keys nor the
// legacy domain key, sorted.
func unknownFileKeys(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var out []string
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for k, val := range m {
			key := prefix + strings.ToLower(k)
			if sub, ok := val.(map[string]any); ok && !slices.Contains(configKeys, key) {
				walk(key+".", sub)
				continue
			}
			if key != "domain" && !slices.Contains(configKeys, key) {
				out = append(out, key)
			}
		}
	}
	walk("", m)
	slices.Sort(out)
	return out, nil
}

// defaultConfigPath returns ~/.master-server/config.yaml, or "" without a home.
func defaultConfigPath(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, configDirName, configFileName)
}

// findConfigFile returns the config file to read, or "" when there is none.
// A -c file must exist.
func findConfigFile(opts loadOptions) (string, error) {
	if opts.File != "" {
		if _, err := os.Stat(opts.File); err != nil {
			return "", fmt.Errorf("config file %s: %w", opts.File, err)
		}
		return opts.File, nil
	}
	var candidates []string
	if p := defaultConfigPath(opts.HomeDir); p != "" {
		candidates = append(candidates, p)
	}
	if opts.ExeDir != "" {
		candidates = append(candidates, filepath.Join(opts.ExeDir, configFileName))
	}
	for _, p := range candidates {
		_, err := os.Stat(p)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("config file %s: %w", p, err)
		}
	}
	return "", nil
}

// configPathInUse returns the file setup writes to: the -c file, the file
// found by the search, or the default location.
func configPathInUse(opts loadOptions) (string, error) {
	p, err := findConfigFile(opts)
	if err != nil {
		return "", err
	}
	if p == "" {
		p = defaultConfigPath(opts.HomeDir)
	}
	if p == "" {
		return "", errors.New("no config file given and no home directory to store one")
	}
	return p, nil
}

// loadConfig builds the configuration from, in decreasing precedence, the
// port flag, MASTERSERVER_* environment variables, the config file and the
// defaults. With opts.FileOnly it reads only the file and the defaults.
// When no file exists and none was given, it writes the defaults, with an
// empty database driver, to ~/.master-server/config.yaml; a failure to do so
// is only a warning. It warns about unknown keys in the file, unknown
// MASTERSERVER_* variables, and a database URL the memory driver ignores.
// The returned config is not validated.
func loadConfig(opts loadOptions) (config.Config, error) {
	warn := opts.Warn
	if warn == nil {
		warn = io.Discard
	}
	v := viper.New()
	def := config.NewDefaultConfig()
	v.SetDefault("port", def.Port)
	v.SetDefault("host", def.Host)
	v.SetDefault("heartbeatexpiration", def.HeartbeatExpiration)
	v.SetDefault("challengeexpiration", def.ChallengeExpiration)
	v.SetDefault("pagesize", def.PageSize)
	v.SetDefault("ratelimit.persecond", def.RateLimit.PerSecond)
	v.SetDefault("ratelimit.burst", def.RateLimit.Burst)
	v.SetDefault("ratelimit.global", def.RateLimit.Global)
	v.SetDefault("dashboard.port", def.Dashboard.Port)
	v.SetDefault("dashboard.host", def.Dashboard.Host)
	// The driver defaults to empty so that a file with only a database URL
	// resolves to mongo through EffectiveDriver; empty without a URL is memory.
	v.SetDefault("database.driver", "")
	v.SetDefault("database.url", def.Database.URL)
	v.SetDefault("database.name", def.Database.Name)

	file, err := findConfigFile(opts)
	if err != nil {
		return config.Config{}, err
	}
	if file != "" {
		v.SetConfigFile(file)
		v.SetConfigType("yaml")
		if err := v.ReadInConfig(); err != nil {
			return config.Config{}, fmt.Errorf("read config file %s: %w", file, err)
		}
		if v.InConfig("domain") {
			fmt.Fprintf(warn, "warning: %s: the domain key is no longer used; host sets the listen address (default %s)\n", file, def.Host)
		}
		unknown, err := unknownFileKeys(file)
		if err != nil {
			return config.Config{}, fmt.Errorf("read config file %s: %w", file, err)
		}
		for _, k := range unknown {
			fmt.Fprintf(warn, "warning: %s: unknown key %s is ignored\n", file, k)
		}
	} else if p := defaultConfigPath(opts.HomeDir); p != "" {
		// The driver is left empty so that a database URL set later, in
		// the file or the environment, selects mongo.
		firstRun := def
		firstRun.Database.Driver = ""
		if err := writeConfigFile(p, firstRun, true); err != nil {
			fmt.Fprintf(warn, "warning: could not write the default config file: %v\n", err)
		}
	} else {
		fmt.Fprintln(warn, "warning: no home directory, running with the default config")
	}
	if !opts.FileOnly {
		environ := opts.environ()
		for k, val := range envOverrides(environ) {
			v.Set(k, val)
		}
		for _, name := range unknownEnvVars(environ) {
			fmt.Fprintf(warn, "warning: unknown environment variable %s is ignored\n", name)
		}
		if opts.PortSet {
			v.Set("port", opts.Port)
		}
	}
	var cfg config.Config
	if err := v.Unmarshal(&cfg); err != nil {
		return config.Config{}, fmt.Errorf("decode config: %w", err)
	}
	if strings.TrimSpace(cfg.Database.Driver) == "" {
		cfg.Database.Driver = cfg.Database.EffectiveDriver()
	}
	if cfg.Database.EffectiveDriver() == config.DriverMemory && cfg.Database.URL != "" {
		fmt.Fprintln(warn, "warning: database.url is set but database.driver is memory, so the URL is ignored; set database.driver to mongo to use MongoDB")
	}
	return cfg, nil
}

// writeConfigFile writes cfg as YAML to path with mode 0600, replacing the
// mode of an existing file. When mkdir is true the parent directory is
// created with mode 0700 if missing.
func writeConfigFile(path string, cfg config.Config, mkdir bool) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	if mkdir {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
