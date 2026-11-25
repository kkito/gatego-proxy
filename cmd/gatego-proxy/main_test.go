package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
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

func TestInternalDaemonFlagDispatchesWithoutFork(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "test-version"
	if code := run([]string{internalDaemonFlag, "version"}, io.Discard); code != 0 {
		t.Fatalf("__dispatch exit code = %d, want 0", code)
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

func TestFlagsBeforeOrAfterCommand(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v-flags"
	for _, args := range [][]string{
		{"-C", t.TempDir(), "version"},
		{"version", "-p", "9000"},
	} {
		var out bytes.Buffer
		if code := run(args, &out); code != 0 {
			t.Errorf("run(%v) exit code = %d", args, code)
		}
		if !strings.Contains(out.String(), "v-flags") {
			t.Errorf("run(%v) output = %q", args, out.String())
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
