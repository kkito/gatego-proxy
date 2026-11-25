// Command gatego-proxy runs the reverse proxy and its admin API, either in the
// foreground or as a background daemon.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/daemon"
	"github.com/kkito/gatego-proxy/internal/logger"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/server"
)

// version is injected at build time via -ldflags "-X main.version=...".
var version = "dev"

// internalDaemonFlag marks a child process started by `daemon`. It is handled
// before normal argument parsing.
const internalDaemonFlag = "__daemon"

// Flags parsed by newFlagSet. They are stored in package-level variables so
// tests can inspect and reset them.
var (
	configDir string
	proxyPort int
	adminPort int
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

// newFlagSet builds the CLI flag set bound to the package-level flag vars.
func newFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("gatego-proxy", flag.ContinueOnError)
	fs.StringVar(&configDir, "C", config.DefaultDir(), "configuration directory")
	fs.IntVar(&proxyPort, "p", 80, "proxy listen port")
	fs.IntVar(&adminPort, "admin-port", 81, "admin API listen port")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), `Usage: gatego-proxy [flags] <command>

Commands:
  start     run the proxy in the foreground
  daemon    run the proxy in the background
  stop      stop a running daemon
  status    report whether the daemon is running
  version   print the version

Flags:
`)
		fs.PrintDefaults()
	}
	return fs
}

// run parses args and dispatches the requested command. It returns the process
// exit code.
func run(args []string, out io.Writer) int {
	child := false
	if len(args) > 0 && args[0] == internalDaemonFlag {
		// Child process: run start directly, never re-daemonize.
		child = true
		args = args[1:]
	}

	fs := newFlagSet()
	fs.SetOutput(out)
	// Allow flags before or after the subcommand: flags come first, so move
	// the subcommand (the first bare word that is not a flag value) to the
	// front before parsing.
	if err := fs.Parse(moveCommandFirst(args)); err != nil {
		return 2
	}
	args = fs.Args()

	if len(args) == 0 {
		if child {
			return runStart()
		}
		fs.Usage()
		return 2
	}

	cmd := args[0]
	switch cmd {
	case "start":
		return runStart()
	case "daemon":
		return runDaemon(out)
	case "stop":
		return runStop(out)
	case "status":
		return runStatus(out)
	case "version":
		fmt.Fprintln(out, version)
		return 0
	default:
		fmt.Fprintf(out, "unknown command %q\n", cmd)
		fs.Usage()
		return 2
	}
}

// moveCommandFirst rotates args so the subcommand comes first, keeping each
// flag adjacent to its value. It returns args unchanged when args is empty,
// starts with a bare word, or contains no bare word at all.
func moveCommandFirst(args []string) []string {
	if len(args) == 0 || !strings.HasPrefix(args[0], "-") {
		return args
	}
	// Flags registered by newFlagSet all take a value except none; every value
	// here is either a plain string or a number, so a token that does not start
	// with '-' but follows a value-taking flag belongs to that flag.
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if strings.HasPrefix(tok, "-") {
			if !strings.Contains(tok, "=") {
				i++ // skip this flag's value
			}
			continue
		}
		reordered := append([]string{tok}, append(append([]string{}, args[:i]...), args[i+1:]...)...)
		return reordered
	}
	return args
}

// loadManager loads (or creates) the configuration and installs the router
// change callback.
func loadManager(dir string, r *router.Router) (*config.ConfigManager, error) {
	path := filepath.Join(dir, "config.json")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return config.NewManager(path, func(c *config.Config) {
		r.Replace(c.Routes)
	})
}

// runStart runs the proxy in the foreground until a signal arrives.
func runStart() int {
	log := logger.New("info")

	cfgDir := configDir
	if cfgDir == "" {
		cfgDir = config.DefaultDir()
	}
	r := router.New()
	manager, err := loadManager(cfgDir, r)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gatego-proxy: load config: %v\n", err)
		return 1
	}

	if err := applyOverrides(manager); err != nil {
		fmt.Fprintf(os.Stderr, "gatego-proxy: apply overrides: %v\n", err)
		return 1
	}

	cfg := manager.GetConfig()
	r.Replace(cfg.Routes)

	srv := server.New(manager, r)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("starting gatego-proxy", "version", version, "listen", cfg.Listen, "admin", cfg.Admin.Listen)
	if err := srv.Run(ctx, cfg.Listen, cfg.Admin.Listen); err != nil {
		log.Error("server stopped", "error", err)
		return 1
	}
	log.Info("gatego-proxy stopped")
	return 0
}

// applyOverrides rewrites the listen addresses from the CLI flags.
func applyOverrides(manager *config.ConfigManager) error {
	return manager.Mutate(func(c *config.Config) error {
		if proxyPort != 0 {
			c.Listen = fmt.Sprintf(":%d", proxyPort)
		}
		if adminPort != 0 {
			c.Admin.Enabled = true
			c.Admin.Listen = fmt.Sprintf(":%d", adminPort)
		}
		return nil
	})
}

// runDaemon forks a detached child running the normal start path.
func runDaemon(out io.Writer) int {
	cfgDir := configDir
	if cfgDir == "" {
		cfgDir = config.DefaultDir()
	}
	if pid, err := daemon.ReadPID(cfgDir); err == nil && daemon.IsRunning(pid) {
		fmt.Fprintf(out, "already running (pid %d)\n", pid)
		return 1
	}

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(out, "resolve executable: %v\n", err)
		return 1
	}

	childArgs := []string{internalDaemonFlag, "-C", cfgDir, "-p", fmt.Sprint(proxyPort), "--admin-port", fmt.Sprint(adminPort)}
	cmd := exec.Command(exe, childArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(out, "start daemon: %v\n", err)
		return 1
	}

	if err := daemon.WritePID(cfgDir, cmd.Process.Pid); err != nil {
		fmt.Fprintf(out, "write pidfile: %v\n", err)
		_ = cmd.Process.Kill()
		return 1
	}
	fmt.Fprintf(out, "started (pid %d)\n", cmd.Process.Pid)
	return 0
}

// runStop signals a running daemon and waits for it to exit.
func runStop(out io.Writer) int {
	cfgDir := configDir
	if cfgDir == "" {
		cfgDir = config.DefaultDir()
	}
	pid, err := daemon.ReadPID(cfgDir)
	if err != nil {
		fmt.Fprintln(out, "not running")
		return 1
	}
	if !daemon.IsRunning(pid) {
		_ = daemon.RemovePID(cfgDir)
		fmt.Fprintln(out, "not running (stale pidfile removed)")
		return 1
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		fmt.Fprintf(out, "signal daemon: %v\n", err)
		return 1
	}
	if err := waitExit(pid, 10*time.Second); err != nil {
		fmt.Fprintf(out, "wait for daemon: %v\n", err)
		return 1
	}
	if err := daemon.RemovePID(cfgDir); err != nil {
		fmt.Fprintf(out, "remove pidfile: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "stopped (pid %d)\n", pid)
	return 0
}

// waitExit polls until the process no longer exists or timeout elapses.
func waitExit(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !daemon.IsRunning(pid) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("timed out waiting for process to exit")
}

// runStatus prints whether the daemon is running.
func runStatus(out io.Writer) int {
	cfgDir := configDir
	if cfgDir == "" {
		cfgDir = config.DefaultDir()
	}
	pid, err := daemon.ReadPID(cfgDir)
	if err != nil || !daemon.IsRunning(pid) {
		fmt.Fprintln(out, "stopped")
		return 0
	}
	fmt.Fprintf(out, "running (pid %d)\n", pid)
	return 0
}
