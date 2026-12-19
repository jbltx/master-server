package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/AlecAivazis/survey/v2/terminal"
	"golang.org/x/term"

	"github.com/jbltx/master-server/config"
)

// setupAnswers are the values the interactive setup collects.
type setupAnswers struct {
	Port         string
	Host         string
	StatusPort   string `survey:"status_port"`
	Driver       string
	DatabaseURL  string `survey:"database_url"`
	DatabaseName string `survey:"database_name"`
}

// setupDefaults returns the answers to offer as defaults for cfg.
func setupDefaults(cfg config.Config) setupAnswers {
	def := config.NewDefaultConfig()
	a := setupAnswers{
		Port:         strconv.Itoa(int(cfg.Port)),
		Host:         cfg.Host,
		StatusPort:   strconv.Itoa(int(cfg.Dashboard.Port)),
		Driver:       cfg.Database.EffectiveDriver(),
		DatabaseURL:  cfg.Database.URL,
		DatabaseName: cfg.Database.Name,
	}
	if cfg.Port == 0 {
		a.Port = strconv.Itoa(int(def.Port))
	}
	if a.Host == "" {
		a.Host = def.Host
	}
	if a.Driver != config.DriverMemory && a.Driver != config.DriverMongo {
		a.Driver = config.DriverMemory
	}
	return a
}

// validatePort accepts a decimal integer between 1 and 65535.
func validatePort(val any) error {
	s, _ := val.(string)
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 65535 {
		return errors.New("the port must be an integer between 1 and 65535")
	}
	return nil
}

// validateHost accepts an IPv4 address literal.
func validateHost(val any) error {
	s, _ := val.(string)
	if err := config.ValidateIPv4(strings.TrimSpace(s)); err != nil {
		return fmt.Errorf("the listen address %w", err)
	}
	return nil
}

// validateStatusPort accepts a decimal integer between 0 and 65535.
func validateStatusPort(val any) error {
	s, _ := val.(string)
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 || n > 65535 {
		return errors.New("the status page port must be an integer between 0 and 65535")
	}
	return nil
}

// applySetup returns cfg with the answers applied and the values setup does
// not ask for fixed by fixValues.
func applySetup(cfg config.Config, a setupAnswers) (config.Config, error) {
	if err := validatePort(a.Port); err != nil {
		return cfg, err
	}
	port, _ := strconv.Atoi(strings.TrimSpace(a.Port))
	cfg.Port = uint16(port)
	if err := validateHost(a.Host); err != nil {
		return cfg, err
	}
	cfg.Host = strings.TrimSpace(a.Host)
	if err := validateStatusPort(a.StatusPort); err != nil {
		return cfg, err
	}
	statusPort, _ := strconv.Atoi(strings.TrimSpace(a.StatusPort))
	cfg.Dashboard.Port = uint16(statusPort)
	if cfg.Dashboard.Port != 0 && strings.TrimSpace(cfg.Dashboard.Host) == "" {
		cfg.Dashboard.Host = config.NewDefaultConfig().Dashboard.Host
	}
	cfg.Database.Driver = a.Driver
	if a.Driver == config.DriverMongo {
		cfg.Database.URL = strings.TrimSpace(a.DatabaseURL)
		cfg.Database.Name = strings.TrimSpace(a.DatabaseName)
	}
	return fixValues(cfg), nil
}

// fixValues replaces non-positive expirations with the defaults, and a
// ratelimit.burst below 1 with the default when ratelimit.persecond is set.
// Setup does not ask for these values, so it could not fix them otherwise.
func fixValues(cfg config.Config) config.Config {
	def := config.NewDefaultConfig()
	if cfg.HeartbeatExpiration <= 0 {
		cfg.HeartbeatExpiration = def.HeartbeatExpiration
	}
	if cfg.ChallengeExpiration <= 0 {
		cfg.ChallengeExpiration = def.ChallengeExpiration
	}
	if cfg.RateLimit.PerSecond > 0 && cfg.RateLimit.Burst < 1 {
		cfg.RateLimit.Burst = def.RateLimit.Burst
	}
	return cfg
}

// Seams for tests of the automatic setup in runRoot, which needs a terminal.
var (
	stdinIsTerminal = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	autoSetup       = runSetup
)

// errSetupCancelled is returned by askSetup when the user presses Ctrl-C.
var errSetupCancelled = errors.New("setup cancelled")

// askSetup prompts on the terminal for the setup answers, starting from cfg.
func askSetup(cfg config.Config, out io.Writer) (config.Config, error) {
	fmt.Fprintln(out, "Beginning interactive setup.")
	a := setupDefaults(cfg)
	questions := []*survey.Question{
		{
			Name: "port",
			Prompt: &survey.Input{
				Message: "Port to listen on (the -p flag overrides it)",
				Default: a.Port,
			},
			Validate: validatePort,
		},
		{
			Name: "host",
			Prompt: &survey.Input{
				Message: "Listen address",
				Default: a.Host,
				Help:    "IPv4 address to listen on; 0.0.0.0 means every interface",
			},
			Validate: validateHost,
		},
		{
			Name: "status_port",
			Prompt: &survey.Input{
				Message: "Status page port (0 to turn it off)",
				Default: a.StatusPort,
			},
			Validate: validateStatusPort,
		},
		{
			Name: "driver",
			Prompt: &survey.Select{
				Message: "Storage driver",
				Options: []string{config.DriverMemory, config.DriverMongo},
				Default: a.Driver,
			},
		},
	}
	if err := survey.Ask(questions, &a); err != nil {
		return cfg, setupErr(err)
	}
	if a.Driver == config.DriverMongo {
		mongoQuestions := []*survey.Question{
			{
				Name: "database_url",
				Prompt: &survey.Input{
					Message: "MongoDB URL",
					Default: a.DatabaseURL,
					Help:    "For example mongodb://<user>:<password>@<host>[:<port>]",
				},
				Validate: survey.Required,
			},
			{
				Name: "database_name",
				Prompt: &survey.Input{
					Message: "MongoDB database name",
					Default: a.DatabaseName,
				},
				Validate: survey.Required,
			},
		}
		if err := survey.Ask(mongoQuestions, &a); err != nil {
			return cfg, setupErr(err)
		}
	}
	return applySetup(cfg, a)
}

func setupErr(err error) error {
	if errors.Is(err, terminal.InterruptErr) {
		return errSetupCancelled
	}
	return err
}

// runSetup prompts, then saves the result to path with mode 0600. A
// cancelled setup prints a message, saves nothing and returns nil. The
// boolean reports whether the config was saved. After saving it prints a
// note for each name in overrides, the MASTERSERVER_* variables set in the
// environment, which take precedence over the saved file.
func runSetup(cfg config.Config, path string, overrides []string, out io.Writer) (bool, error) {
	newCfg, err := askSetup(cfg, out)
	if errors.Is(err, errSetupCancelled) {
		fmt.Fprintln(out, "Setup cancelled.")
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("interactive setup: %w", err)
	}
	return saveSetup(newCfg, path, overrides, out)
}

// saveSetup validates cfg, saves it to path and prints the notes of
// runSetup. The boolean reports whether the config was saved.
func saveSetup(newCfg config.Config, path string, overrides []string, out io.Writer) (bool, error) {
	if err := newCfg.Validate(); err != nil {
		return false, err
	}
	if err := writeConfigFile(path, newCfg, true); err != nil {
		return false, fmt.Errorf("save config: %w", err)
	}
	fmt.Fprintf(out, "Configuration saved to %s.\n", path)
	for _, name := range overrides {
		fmt.Fprintf(out, "Note: %s is set in the environment and overrides the config file.\n", name)
	}
	return true, nil
}
