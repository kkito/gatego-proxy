package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
	"github.com/kkito/gatego-proxy/internal/daemon"
)

func TestFlagDefaults(t *testing.T) {
	oldDir, oldPort, oldAdminPort := configDir, proxyPort, adminPort
	t.Cleanup(func() { configDir, proxyPort, adminPort = oldDir, oldPort, oldAdminPort })
	configDir, proxyPort, adminPort = "", 0, 0

	set := newFlagSet()
	if got := set.Lookup("C").DefValue; got != config.DefaultDir() {
		t.Errorf("-C default = %q, want %q", got, config.DefaultDir())
	}
	if got := set.Lookup("p").DefValue; got != "80" {
		t.Errorf("-p default = %q, want 80", got)
	}
	if got := set.Lookup("admin-port").DefValue; got != "81" {
		t.Errorf("--admin-port default = %q, want 81", got)
	}
	if got := set.Lookup("tls-port").DefValue; got != "0" {
		t.Errorf("--tls-port default = %q, want 0", got)
	}
	if err := set.Parse(nil); err != nil {
		t.Fatalf("parse empty args: %v", err)
	}
	if configDir != config.DefaultDir() {
		t.Errorf("configDir = %q, want %q", configDir, config.DefaultDir())
	}
	if proxyPort != 80 {
		t.Errorf("proxyPort = %d, want 80", proxyPort)
	}
	if adminPort != 81 {
		t.Errorf("adminPort = %d, want 81", adminPort)
	}
}

func TestVersionOutputContainsVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v-test-123"

	var out bytes.Buffer
	if code := run([]string{"version"}, &out); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if !strings.Contains(out.String(), version) {
		t.Fatalf("version output %q does not contain %q", out.String(), version)
	}
}

func TestUnknownCommandFails(t *testing.T) {
	if code := run([]string{"not-a-command"}, io.Discard); code == 0 {
		t.Fatal("unknown command returned exit code 0")
	}
}

func TestInternalDaemonFlagRejectsExplicitCommand(t *testing.T) {
	for _, cmd := range []string{"version", "start", "daemon", "stop", "status", "bogus"} {
		var out bytes.Buffer
		if code := run([]string{internalDaemonFlag, cmd}, &out); code == 0 {
			t.Errorf("__daemon %s returned 0, want rejection", cmd)
		}
	}
}

func TestDaemonSecondAttemptRejectedWhileLockHeld(t *testing.T) {
	dir := t.TempDir()
	lock, err := daemon.AcquireLock(dir, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	oldDir := configDir
	t.Cleanup(func() { configDir = oldDir })
	configDir = dir
	var out bytes.Buffer
	if code := run([]string{"-C", dir, "daemon"}, &out); code == 0 {
		t.Fatal("second daemon attempt succeeded while lock held")
	}
	if !strings.Contains(strings.ToLower(out.String()), "lock") {
		t.Fatalf("output = %q, want lock error", out.String())
	}
}

func TestDaemonChildStartupFailureReapsAndRemovesPID(t *testing.T) {
	dir := t.TempDir()
	oldDir, oldSpawn, oldConfirm, oldWait := configDir, spawnDaemon, confirmDaemon, waitChild
	t.Cleanup(func() { configDir, spawnDaemon, confirmDaemon, waitChild = oldDir, oldSpawn, oldConfirm, oldWait })
	configDir = dir

	waited := 0
	spawnDaemon = func(info daemon.ProcessInfo) (*daemon.ProcessInfo, error) {
		if err := daemon.WriteInfo(dir, info); err != nil {
			t.Fatal(err)
		}
		return &info, nil
	}
	confirmDaemon = func(daemon.ProcessInfo) bool { return false }
	waitChild = func() { waited++ }

	var out bytes.Buffer
	if code := run([]string{"-C", dir, "daemon"}, &out); code == 0 {
		t.Fatal("daemon reported success for a child that exited early")
	}
	if waited == 0 {
		t.Fatal("waitChild was not called after early child exit")
	}
	if _, err := os.Stat(daemon.PIDFilePath(dir)); !os.IsNotExist(err) {
		t.Fatalf("pidfile not removed after child failure: %v", err)
	}
}

func TestDaemonWriteInfoFailureKillsChildAndCleansState(t *testing.T) {
	dir := t.TempDir()
	oldDir, oldSpawn, oldConfirm, oldWrite, oldKill := configDir, spawnDaemon, confirmDaemon, writeInfo, killChild
	t.Cleanup(func() {
		configDir, spawnDaemon, confirmDaemon, writeInfo, killChild = oldDir, oldSpawn, oldConfirm, oldWrite, oldKill
	})
	configDir = dir

	info := daemon.ProcessInfo{PID: 424242, StartTime: 7}
	spawnDaemon = func(daemon.ProcessInfo) (*daemon.ProcessInfo, error) { return &info, nil }
	writeInfo = func(string, daemon.ProcessInfo) error { return errors.New("disk full") }
	confirmDaemon = func(daemon.ProcessInfo) bool {
		t.Fatal("confirmDaemon called after failed pidfile write")
		return false
	}

	killed := []daemon.ProcessInfo{}
	killChild = func(i daemon.ProcessInfo) error {
		killed = append(killed, i)
		return nil
	}

	// Leave partial state behind to verify cleanup.
	if err := daemon.WriteInfo(dir, info); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if code := run([]string{"-C", dir, "daemon"}, &out); code == 0 {
		t.Fatal("daemon reported success after failed pidfile write")
	}
	if len(killed) != 1 || killed[0] != info {
		t.Fatalf("killChild calls = %+v, want one call for %+v", killed, info)
	}
	if _, err := os.Stat(daemon.PIDFilePath(dir)); !os.IsNotExist(err) {
		t.Fatalf("pidfile not removed: %v", err)
	}
	if !strings.Contains(out.String(), "write pidfile") {
		t.Fatalf("output = %q, want write pidfile error", out.String())
	}
}

func TestDaemonChildStartupSuccess(t *testing.T) {
	dir := t.TempDir()
	oldDir, oldSpawn, oldConfirm, oldWait := configDir, spawnDaemon, confirmDaemon, waitChild
	t.Cleanup(func() { configDir, spawnDaemon, confirmDaemon, waitChild = oldDir, oldSpawn, oldConfirm, oldWait })
	configDir = dir

	spawnDaemon = func(info daemon.ProcessInfo) (*daemon.ProcessInfo, error) { return &info, nil }
	confirmDaemon = func(daemon.ProcessInfo) bool { return true }
	waitChild = func() { t.Fatal("waitChild called for a healthy child") }

	var out bytes.Buffer
	if code := run([]string{"-C", dir, "daemon"}, &out); code != 0 {
		t.Fatalf("daemon exit code = %d, output = %q", code, out.String())
	}
	if _, err := daemon.ReadPID(dir); err != nil {
		t.Fatalf("pidfile missing after successful start: %v", err)
	}
}

func TestInternalDaemonFlagImpliesStart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	// The child flag alone must attempt a start (which fails immediately
	// because the config path is unusable), not print CLI usage.
	if code := run([]string{internalDaemonFlag, "-C", dir}, &out); code == 0 {
		t.Fatal("expected a failed start with an unusable config dir")
	}
	if strings.Contains(out.String(), "Usage:") {
		t.Fatalf("child process printed CLI usage: %q", out.String())
	}
}

func TestStatusStopped(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if code := run([]string{"-C", dir, "status"}, &out); code != 0 {
		t.Errorf("status exit code = %d, want 0", code)
	}
	if !strings.Contains(strings.ToLower(out.String()), "stopped") {
		t.Fatalf("status output = %q, want 'stopped'", out.String())
	}
}

func TestStatusRejectsStaleIdentity(t *testing.T) {
	dir := t.TempDir()
	info, err := daemon.CurrentProcessInfo()
	if err != nil {
		t.Fatal(err)
	}
	stale := daemon.ProcessInfo{PID: info.PID, StartTime: info.StartTime + 1}
	if err := daemon.WriteInfo(dir, stale); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run([]string{"-C", dir, "status"}, &out); code != 0 {
		t.Fatalf("status exit code = %d", code)
	}
	if !strings.Contains(out.String(), "stopped") {
		t.Fatalf("status accepted stale identity: %q", out.String())
	}
}

func TestFlagsBeforeOrAfterCommand(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v-flags"
	for _, args := range [][]string{
		{"version", "-C", t.TempDir(), "-p", "9000"},
		{"-C", t.TempDir(), "version"},
		{"version", "--admin-port", "19000"},
	} {
		var out bytes.Buffer
		if code := run(args, &out); code != 0 {
			t.Errorf("run(%v) exit code = %d, output = %q", args, code, out.String())
			continue
		}
		if !strings.Contains(out.String(), "v-flags") {
			t.Errorf("run(%v) output = %q", args, out.String())
		}
	}
}

// parseAndInspect runs a command whose handler records parsed globals without
// starting a server or forking a process. It keeps value assertions hermetic.
func parseAndInspect(t *testing.T, args []string) (dir string, proxy, admin int, code int) {
	t.Helper()
	oldDir, oldPort, oldAdmin := configDir, proxyPort, adminPort
	oldDispatch, oldStart := dispatch, startWithFlags
	t.Cleanup(func() {
		configDir, proxyPort, adminPort = oldDir, oldPort, oldAdmin
		dispatch, startWithFlags = oldDispatch, oldStart
	})
	capture := func(inDir string, inProxy, inAdmin int) int {
		dir, proxy, admin = inDir, inProxy, inAdmin
		return 0
	}
	dispatch = func(_ string, _ io.Writer, d string, p, a int) int { return capture(d, p, a) }
	startWithFlags = capture
	code = run(args, io.Discard)
	return dir, proxy, admin, code
}

func TestFlagsAfterSubcommandAreParsed(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"start", "-C", dir, "-p", "18080", "--admin-port", "18081"},
		{"-C", dir, "-p", "18080", "--admin-port", "18081", "start"},
		{"daemon", "-C", dir, "-p", "18080", "--admin-port", "18081"},
		{"-C", dir, "daemon", "-p", "18080", "--admin-port", "18081"},
	} {
		gotDir, gotProxy, gotAdmin, code := parseAndInspect(t, args)
		if code != 0 {
			t.Errorf("run(%v) exit code = %d, want 0", args, code)
		}
		if gotDir != dir || gotProxy != 18080 || gotAdmin != 18081 {
			t.Errorf("run(%v) parsed (%q, %d, %d), want (%q, 18080, 18081)", args, gotDir, gotProxy, gotAdmin, dir)
		}
	}
}

func TestFlagsAfterSubcommandEqualFormAreParsed(t *testing.T) {
	dir := t.TempDir()
	gotDir, gotProxy, gotAdmin, code := parseAndInspect(t, []string{
		"start", "-C=" + dir, "-p=18080", "--admin-port=18081",
	})
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if gotDir != dir || gotProxy != 18080 || gotAdmin != 18081 {
		t.Fatalf("parsed (%q, %d, %d), want (%q, 18080, 18081)", gotDir, gotProxy, gotAdmin, dir)
	}
}

func TestExtraPositionalArgsRejected(t *testing.T) {
	for _, args := range [][]string{
		{"start", "extra"},
		{"version", "-p", "9000", "extra"},
		{"-C", t.TempDir(), "status", "another"},
	} {
		var out bytes.Buffer
		if code := run(args, &out); code == 0 {
			t.Errorf("run(%v) accepted extra positional args", args)
		}
	}
}

func TestDaemonChildArgsCarryOverrides(t *testing.T) {
	dir := t.TempDir()
	oldDir, oldPort, oldAdmin := configDir, proxyPort, adminPort
	oldSpawn, oldConfirm, oldWait := spawnDaemon, confirmDaemon, waitChild
	t.Cleanup(func() {
		configDir, proxyPort, adminPort = oldDir, oldPort, oldAdmin
		spawnDaemon, confirmDaemon, waitChild = oldSpawn, oldConfirm, oldWait
	})
	configDir, proxyPort, adminPort = "", 0, 0

	var childArgs []string
	spawnDaemon = func(info daemon.ProcessInfo) (*daemon.ProcessInfo, error) {
		childArgs = append([]string(nil), lastSpawnArgs...)
		return &info, nil
	}
	confirmDaemon = func(daemon.ProcessInfo) bool { return true }
	waitChild = func() {}

	var out bytes.Buffer
	if code := run([]string{"daemon", "-C", dir, "-p", "18080", "--admin-port", "18081"}, &out); code != 0 {
		t.Fatalf("daemon exit code = %d, output = %q", code, out.String())
	}
	want := []string{internalDaemonFlag, "-C", dir, "-p", "18080", "--admin-port", "18081"}
	if len(childArgs) != len(want) {
		t.Fatalf("child args = %v, want %v", childArgs, want)
	}
	for i := range want {
		if childArgs[i] != want[i] {
			t.Fatalf("child args = %v, want %v", childArgs, want)
		}
	}
}

func TestFlagSetDetails(t *testing.T) {
	oldDir, oldPort, oldAdminPort := configDir, proxyPort, adminPort
	t.Cleanup(func() { configDir, proxyPort, adminPort = oldDir, oldPort, oldAdminPort })

	set := newFlagSet()
	if set.Name() != "gatego-proxy" {
		t.Errorf("flagset name = %q", set.Name())
	}
	var usage bytes.Buffer
	set.SetOutput(&usage)
	set.Usage()
	for _, cmd := range []string{"start", "daemon", "stop", "status", "version"} {
		if !strings.Contains(usage.String(), cmd) {
			t.Errorf("usage does not document %q", cmd)
		}
	}

	configDir, proxyPort, adminPort = "", 0, 0
	if err := set.Parse([]string{"--admin-port=9090"}); err != nil {
		t.Fatal(err)
	}
	if adminPort != 9090 {
		t.Fatalf("adminPort = %d, want 9090", adminPort)
	}

	bad := newFlagSet()
	bad.SetOutput(io.Discard)
	if err := bad.Parse([]string{"-p", "nope"}); err == nil {
		t.Fatal("-p accepted a non-integer")
	}
}

func TestVersionDefaultNotEmpty(t *testing.T) {
	if version == "" {
		t.Fatal("main.version must not be empty by default")
	}
}

func TestNoArgsFails(t *testing.T) {
	if code := run(nil, io.Discard); code == 0 {
		t.Fatal("no arguments returned exit code 0")
	}
}

func TestTLSFlagParsed(t *testing.T) {
	oldDir, oldProxy, oldAdmin, oldTLS := configDir, proxyPort, adminPort, tlsPort
	t.Cleanup(func() { configDir, proxyPort, adminPort, tlsPort = oldDir, oldProxy, oldAdmin, oldTLS })
	configDir, proxyPort, adminPort, tlsPort = "", 0, 0, 0

	oldDispatch, oldStart := dispatch, startWithFlags
	t.Cleanup(func() { dispatch, startWithFlags = oldDispatch, oldStart })
	dispatch = func(string, io.Writer, string, int, int) int { return 0 }
	startWithFlags = func(string, int, int) int { return 0 }
	var out bytes.Buffer
	if code := run([]string{"-p", "18080", "--tls-port", "18443", "--admin-port", "18081", "start"}, &out); code != 0 {
		t.Fatalf("run exit = %d, output = %q", code, out.String())
	}
	if tlsPort != 18443 {
		t.Fatalf("tlsPort = %d, want 18443", tlsPort)
	}
}

func TestApplyOverridesTLSPort(t *testing.T) {
	old := tlsPort
	t.Cleanup(func() { tlsPort = old })
	path := filepath.Join(t.TempDir(), "config.json")
	m, err := config.NewManager(path, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	tlsPort = 18443
	if err := applyOverrides(m); err != nil {
		t.Fatalf("applyOverrides: %v", err)
	}
	if got := m.GetConfig().TLSListen; got != ":18443" {
		t.Fatalf("TLSListen = %q, want :18443", got)
	}
}
