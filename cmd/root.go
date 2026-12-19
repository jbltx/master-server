// Package cmd implements the master-server command line.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/jbltx/master-server/client"
	"github.com/jbltx/master-server/config"
	"github.com/jbltx/master-server/server"
	"github.com/jbltx/master-server/status"
	"github.com/jbltx/master-server/store"
)

// Execute runs the master-server command line with os.Args.
func Execute() error {
	return NewRootCmd().Execute()
}

// buildVersion is set at link time with
// -ldflags "-X github.com/jbltx/master-server/cmd.buildVersion=<version>",
// for builds that have no module version, such as container images.
var buildVersion string

// version returns buildVersion when set, else the module version from the
// build info, or "dev".
func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

// configFlags holds the flags shared by the root and setup commands.
type configFlags struct {
	file string
	port uint16
}

func (f *configFlags) options(cmd *cobra.Command) loadOptions {
	opts := loadOptions{File: f.file, Warn: cmd.ErrOrStderr()}
	if pf := cmd.Flags().Lookup("port"); pf != nil && pf.Changed {
		opts.Port, opts.PortSet = f.port, true
	}
	if home, err := os.UserHomeDir(); err == nil {
		opts.HomeDir = home
	}
	if exe, err := os.Executable(); err == nil {
		opts.ExeDir = filepath.Dir(exe)
	}
	return opts
}

// NewRootCmd returns the master-server command with its subcommands.
func NewRootCmd() *cobra.Command {
	var (
		flags   configFlags
		verbose bool
	)
	root := &cobra.Command{
		Use:           "master-server",
		Short:         "Master server for Valve's legacy Master Server Query Protocol",
		Version:       version(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			level := slog.LevelInfo
			if verbose {
				level = slog.LevelDebug
			}
			logger := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: level}))
			return runRoot(cmd, flags.options(cmd), logger)
		},
	}
	// The flag has no default: without it the configured port is used.
	root.Flags().Uint16VarP(&flags.port, "port", "p", 0, "UDP port to listen on; overrides MASTERSERVER_PORT and the config file")
	addConfigFileFlag(root, &flags)
	root.Flags().BoolVarP(&verbose, "verbose", "v", false, "log at debug level")
	root.AddCommand(newSetupCmd(&flags), newClientCmd())
	return root
}

func runRoot(cmd *cobra.Command, opts loadOptions, logger *slog.Logger) error {
	cfg, err := loadConfig(opts)
	if err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		out := cmd.ErrOrStderr()
		fmt.Fprintf(out, "Invalid configuration: %v\n", err)
		fileOpts := opts
		fileOpts.FileOnly, fileOpts.Warn = true, nil
		fileCfg, err := loadConfig(fileOpts)
		if err != nil {
			return err
		}
		if fileCfg.Validate() == nil {
			// Setup edits only the file, which is already valid.
			return errors.New("invalid configuration from the -p flag or MASTERSERVER_* environment variables; setup cannot fix it, change or unset them")
		}
		if !stdinIsTerminal() {
			return errors.New("invalid configuration; run master-server setup in a terminal or fix the config file")
		}
		path, err := configPathInUse(opts)
		if err != nil {
			return err
		}
		saved, err := autoSetup(fileCfg, path, overrideVarNames(opts.environ()), cmd.OutOrStdout())
		if err != nil {
			return err
		}
		if !saved {
			// Cancelled: the server did not start, so do not exit 0.
			return errors.New("setup cancelled; the configuration is still invalid")
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Start master-server again to use it.")
		return nil
	}
	return serve(cmd.Context(), cfg, logger)
}

func serve(parent context.Context, cfg config.Config, logger *slog.Logger) error {
	if parent == nil {
		parent = context.Background()
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	driver := cfg.Database.EffectiveDriver()
	st, err := store.Open(ctx, driver, store.Options{
		HeartbeatExpiration: time.Duration(cfg.HeartbeatExpiration) * time.Second,
		ChallengeExpiration: time.Duration(cfg.ChallengeExpiration) * time.Second,
		URL:                 cfg.Database.URL,
		Name:                cfg.Database.Name,
	})
	if err != nil {
		if driver == config.DriverMongo && !slices.Contains(store.Drivers(), config.DriverMongo) {
			return fmt.Errorf("%w; this binary was built with -tags nomongo, rebuild it without that tag to use MongoDB", err)
		}
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := st.Close(closeCtx); err != nil {
			logger.Error("closing the store", slog.Any("err", err))
		}
	}()
	srv := server.New(st,
		server.WithLogger(logger),
		server.WithRateLimit(cfg.RateLimit.PerSecond, cfg.RateLimit.Burst),
		server.WithGlobalRateLimit(cfg.RateLimit.Global),
		server.WithPageSize(cfg.PageSize),
	)
	udpAddr := net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.Port)))
	if cfg.Dashboard.Port == 0 {
		return srv.ListenAndServe(ctx, udpAddr)
	}
	if a, err := netip.ParseAddr(cfg.Dashboard.Host); err == nil && !a.IsLoopback() {
		logger.Warn("the status page has no authentication and is reachable from other machines",
			slog.String("host", cfg.Dashboard.Host))
	}
	page := status.New(status.Config{Version: version(), Store: st, Stats: srv.Stats, Logger: logger})
	statusAddr := net.JoinHostPort(cfg.Dashboard.Host, strconv.Itoa(int(cfg.Dashboard.Port)))
	return runBoth(ctx,
		func(ctx context.Context) error { return srv.ListenAndServe(ctx, udpAddr) },
		func(ctx context.Context) error {
			if err := page.ListenAndServe(ctx, statusAddr); err != nil {
				return fmt.Errorf("status page: %w", err)
			}
			return nil
		},
	)
}

// runBoth runs a and b until ctx is done. When one returns an error, the
// other is cancelled. It returns after both have returned, with the first
// error, or nil.
func runBoth(ctx context.Context, a, b func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
	)
	for _, f := range []func(context.Context) error{a, b} {
		wg.Go(func() {
			if err := f(ctx); err != nil {
				once.Do(func() { firstErr = err })
				cancel()
			}
		})
	}
	wg.Wait()
	return firstErr
}

func addConfigFileFlag(cmd *cobra.Command, flags *configFlags) {
	cmd.Flags().StringVarP(&flags.file, "config-file", "c", "", "config file (default $HOME/.master-server/config.yaml)")
}

func newSetupCmd(flags *configFlags) *cobra.Command {
	setup := &cobra.Command{
		Use:   "setup",
		Short: "Run the interactive setup and save the config file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := flags.options(cmd)
			opts.FileOnly = true
			cfg, err := loadConfig(opts)
			if err != nil {
				return err
			}
			path, err := configPathInUse(opts)
			if err != nil {
				return err
			}
			_, err = runSetup(cfg, path, overrideVarNames(opts.environ()), cmd.OutOrStdout())
			return err
		},
	}
	addConfigFileFlag(setup, flags)
	return setup
}

func newClientCmd() *cobra.Command {
	var timeout time.Duration
	c := &cobra.Command{
		Use:   "client <host:port>",
		Short: "Query a master server interactively (LIST, JOIN, QUIT, HELP, STOP)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := client.Dial(args[0], client.WithTimeout(timeout))
			if err != nil {
				return err
			}
			defer cl.Close()
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			err = client.RunREPL(ctx, cl, cmd.InOrStdin(), cmd.OutOrStdout())
			if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
				// Ctrl-C or SIGTERM ended the session: exit like a shell
				// does after an interrupt, without an error line.
				// os.Exit skips the deferred calls, so run them first.
				stop()
				cl.Close()
				os.Exit(130)
			}
			return err
		},
	}
	c.Flags().DurationVar(&timeout, "timeout", 3*time.Second, "time to wait for each reply")
	return c
}
