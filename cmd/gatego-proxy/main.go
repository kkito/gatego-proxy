// Command gatego-proxy runs the reverse proxy and its admin API, either in the
// foreground or as a background daemon.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kkito/gatego-proxy/internal/cert"
	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/daemon"
	"github.com/kkito/gatego-proxy/internal/logger"
	"github.com/kkito/gatego-proxy/internal/router"
	"github.com/kkito/gatego-proxy/internal/server"
	"github.com/kkito/gatego-proxy/internal/stream"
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
	tlsPort   int
)

// lastSpawnArgs records the argv of the most recent daemon child spawn.
var lastSpawnArgs []string

// Injectable helpers keep daemon lifecycle tests hermetic: no unit test
// forks a real background process.
var (
	spawnDaemon = defaultSpawnDaemon
	writeInfo   = daemon.WriteInfo
	killChild   = func(info daemon.ProcessInfo) error {
		return syscall.Kill(info.PID, syscall.SIGKILL)
	}
	confirmDaemon = func(info daemon.ProcessInfo) bool {
		// Give a freshly forked child a short window to fail before
		// reporting success.
		deadline := time.Now().Add(300 * time.Millisecond)
		for time.Now().Before(deadline) {
			if !daemon.IsRunningInfo(info) {
				return false
			}
			time.Sleep(20 * time.Millisecond)
		}
		return daemon.IsRunningInfo(info)
	}
	waitChild = func() {}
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
	fs.IntVar(&tlsPort, "tls-port", 0, "HTTPS listen port (0 keeps the configured value)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), `Usage: gatego-proxy [flags] <command> [flags]

Flags may appear before or after the subcommand.

Commands:
  start     run the proxy in the foreground
  daemon    run the proxy in the background
  stop      stop a running daemon
  status    report whether the daemon is running
  version   print the version
  __daemon  internal child process (flags only, no subcommand)

Flags:
`)
		fs.PrintDefaults()
	}
	return fs
}

// findCommandToken returns the index of the first non-flag token in args.
// Known value flags skip their following argument, and --name=value forms
// never consume a separate value. This lets the command appear before or after
// any combination of flags.
func findCommandToken(args []string) (int, bool) {
	valueFlags := map[string]bool{"-C": true, "-p": true, "--admin-port": true, "--tls-port": true}
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			if i+1 < len(args) {
				return i + 1, true
			}
			return 0, false
		}
		if strings.HasPrefix(tok, "-") {
			name := tok
			if j := strings.Index(tok, "="); j >= 0 {
				name = tok[:j]
			} else if valueFlags[name] && i+1 < len(args) {
				i++
			}
			continue
		}
		return i, true
	}
	return 0, false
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

	cmdIndex, hasCommand := findCommandToken(args)
	if child && hasCommand {
		fmt.Fprintf(out, "%s flag does not accept a subcommand: %s\n", internalDaemonFlag, args[cmdIndex])
		return 2
	}

	cmd := ""
	if hasCommand {
		cmd = args[cmdIndex]
		if !knownCommand(cmd) {
			fmt.Fprintf(out, "unknown command %q\n", cmd)
			newFlagSet().Usage()
			return 2
		}
		// Remove only the command token; flags on both sides stay in order.
		args = append(append([]string(nil), args[:cmdIndex]...), args[cmdIndex+1:]...)
	}

	fs := newFlagSet()
	fs.SetOutput(out)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if rest := fs.Args(); len(rest) != 0 {
		fmt.Fprintf(out, "unexpected argument %q\n", rest[0])
		fs.Usage()
		return 2
	}

	if child {
		return startWithFlags(configDir, proxyPort, adminPort)
	}
	if !hasCommand {
		fs.Usage()
		return 2
	}
	return dispatch(cmd, out, configDir, proxyPort, adminPort)
}

func knownCommand(cmd string) bool {
	switch cmd {
	case "start", "daemon", "stop", "status", "version":
		return true
	}
	return false
}

// dispatch is a variable so tests can assert parsed flag values without
// starting a server or forking a process.
var dispatch = func(cmd string, out io.Writer, dir string, p, a int) int {
	oldDir, oldPort, oldAdmin := configDir, proxyPort, adminPort
	configDir, proxyPort, adminPort = dir, p, a
	defer func() { configDir, proxyPort, adminPort = oldDir, oldPort, oldAdmin }()
	switch cmd {
	case "start":
		return startWithFlags(dir, p, a)
	case "daemon":
		return runDaemon(out)
	case "stop":
		return runStop(out)
	case "status":
		return runStatus(out)
	case "version":
		fmt.Fprintln(out, version)
		return 0
	}
	return 2
}

// startWithFlags is a variable so tests can inspect parsed values without
// binding ports.
var startWithFlags = func(_ string, _, _ int) int { return runStart() }

// loadManager loads (or creates) the configuration and installs the router
// change callback.
func loadManager(dir string, r *router.Router) (*config.ConfigManager, *stream.Router, error) {
	path := filepath.Join(dir, "config.json")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	sr := stream.NewRouter()
	manager, err := config.NewManager(path, func(c *config.Config) {
		r.Replace(c.Routes)
		sr.Replace(c.StreamRules)
	})
	if err != nil {
		return nil, nil, err
	}
	return manager, sr, nil
}

// runStart runs the proxy in the foreground until a signal arrives.
func runStart() int {
	log := logger.New("info")

	cfgDir := configDir
	if cfgDir == "" {
		cfgDir = config.DefaultDir()
	}
	r := router.New()
	manager, sr, err := loadManager(cfgDir, r)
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
	sr.Replace(cfg.StreamRules)

	store, err := cert.NewStore(filepath.Join(cfgDir, "certs"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "gatego-proxy: cert store: %v\n", err)
		return 1
	}
	certManager, err := cert.NewManager(manager.Live, store, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gatego-proxy: cert manager: %v\n", err)
		return 1
	}

	srv := server.NewWithCert(manager, r, certManager).NewWithStreamRouter(sr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go certManager.RunRenewLoop(ctx, 6*time.Hour)

	log.Info("starting gatego-proxy", "version", version, "listen", cfg.Listen, "tls", cfg.TLSListen, "admin", cfg.Admin.Listen)
	if err := srv.RunWithTLS(ctx, manager, certManager, cfg.Listen, cfg.TLSListen, cfg.Admin.Listen); err != nil {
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
			// Keep a configured host (e.g. 127.0.0.1:81) instead of always
			// rewriting to :<port>. A bare ":81" (or empty) still gets the
			// CLI port applied so existing configs keep working.
			if host, _, err := net.SplitHostPort(c.Admin.Listen); err != nil || host == "" {
				c.Admin.Listen = fmt.Sprintf(":%d", adminPort)
			}
		}
		if tlsPort != 0 {
			c.TLSListen = fmt.Sprintf(":%d", tlsPort)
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

	// Serialize the running check, fork, and pidfile write. Without this
	// lock two concurrent `daemon` calls could both fork and overwrite the
	// pidfile, leaking a second process.
	lock, err := daemon.AcquireLock(cfgDir, os.Getpid())
	if err != nil {
		fmt.Fprintf(out, "daemon lock: %v\n", err)
		return 1
	}
	defer lock.Close()

	if info, err := daemon.ReadInfo(cfgDir); err == nil && daemon.IsRunningInfo(info) {
		fmt.Fprintf(out, "already running (pid %d)\n", info.PID)
		return 1
	}

	child := daemon.ProcessInfo{PID: os.Getpid(), StartTime: 1}
	declaredArgs := []string{internalDaemonFlag, "-C", cfgDir, "-p", fmt.Sprint(proxyPort), "--admin-port", fmt.Sprint(adminPort)}
	lastSpawnArgs = append([]string(nil), declaredArgs...)
	info, err := spawnDaemon(child)
	if err != nil {
		fmt.Fprintf(out, "start daemon: %v\n", err)
		return 1
	}
	if err := writeInfo(cfgDir, *info); err != nil {
		fmt.Fprintf(out, "write pidfile: %v\n", err)
		if killErr := killChild(*info); killErr != nil {
			fmt.Fprintf(out, "kill child: %v\n", killErr)
		}
		if removeErr := daemon.RemoveInfo(cfgDir); removeErr != nil {
			fmt.Fprintf(out, "remove pidfile: %v\n", removeErr)
		}
		return 1
	}

	if !confirmDaemon(*info) {
		fmt.Fprintf(out, "daemon exited during startup\n")
		waitChild()
		if err := daemon.RemoveInfo(cfgDir); err != nil {
			fmt.Fprintf(out, "remove pidfile: %v\n", err)
		}
		return 1
	}
	fmt.Fprintf(out, "started (pid %d)\n", info.PID)
	return 0
}

// defaultSpawnDaemon forks the current binary as a detached child using the
// internal start flag, and records the child's process identity.
func defaultSpawnDaemon(_ daemon.ProcessInfo) (*daemon.ProcessInfo, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cfgDir := configDir
	if cfgDir == "" {
		cfgDir = config.DefaultDir()
	}
	childArgs := []string{internalDaemonFlag, "-C", cfgDir, "-p", fmt.Sprint(proxyPort), "--admin-port", fmt.Sprint(adminPort)}
	cmd := exec.Command(exe, childArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// Reap the child if anything below fails, so we never leave a zombie.
	ok := false
	defer func() {
		if !ok {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	info, err := daemonInfoForPID(cmd.Process.Pid)
	if err != nil {
		return nil, err
	}
	ok = true
	return &info, nil
}

// daemonInfoForPID is a variable so tests can substitute a fake identity.
var daemonInfoForPID = func(pid int) (daemon.ProcessInfo, error) {
	return daemon.InfoForPID(pid)
}

// runStop signals a running daemon and waits for it to exit.
func runStop(out io.Writer) int {
	cfgDir := configDir
	if cfgDir == "" {
		cfgDir = config.DefaultDir()
	}
	info, err := daemon.ReadInfo(cfgDir)
	if err != nil {
		fmt.Fprintln(out, "not running")
		return 1
	}
	if !daemon.IsRunningInfo(info) {
		_ = daemon.RemoveInfo(cfgDir)
		fmt.Fprintln(out, "not running (stale pidfile removed)")
		return 1
	}
	if err := syscall.Kill(info.PID, syscall.SIGTERM); err != nil {
		fmt.Fprintf(out, "signal daemon: %v\n", err)
		return 1
	}
	if err := waitExit(info, 10*time.Second); err != nil {
		fmt.Fprintf(out, "wait for daemon: %v\n", err)
		return 1
	}
	if err := daemon.RemoveInfo(cfgDir); err != nil {
		fmt.Fprintf(out, "remove pidfile: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "stopped (pid %d)\n", info.PID)
	return 0
}

// waitExit polls until the process no longer exists or timeout elapses.
func waitExit(info daemon.ProcessInfo, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !daemon.IsRunningInfo(info) {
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
	info, err := daemon.ReadInfo(cfgDir)
	if err != nil || !daemon.IsRunningInfo(info) {
		fmt.Fprintln(out, "stopped")
		return 0
	}
	fmt.Fprintf(out, "running (pid %d)\n", info.PID)
	return 0
}
