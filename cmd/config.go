package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
// defaults. When no file exists and none was given, it writes the defaults
// to ~/.master-server/config.yaml; a failure to do so is only a warning.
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
	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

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
	} else if p := defaultConfigPath(opts.HomeDir); p != "" {
		if err := writeConfigFile(p, def, true); err != nil {
			fmt.Fprintf(warn, "warning: could not write the default config file: %v\n", err)
		}
	} else {
		fmt.Fprintln(warn, "warning: no home directory, running with the default config")
	}
	if opts.PortSet {
		v.Set("port", opts.Port)
	}
	var cfg config.Config
	if err := v.Unmarshal(&cfg); err != nil {
		return config.Config{}, fmt.Errorf("decode config: %w", err)
	}
	if strings.TrimSpace(cfg.Database.Driver) == "" {
		cfg.Database.Driver = cfg.Database.EffectiveDriver()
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
