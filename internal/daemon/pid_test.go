package daemon

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestPIDFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := PIDFilePath(dir)
	if filepath.Base(path) != "gatego-proxy.pid" {
		t.Fatalf("unexpected pidfile name: %q", path)
	}

	if err := WritePID(dir, 12345); err != nil {
		t.Fatalf("WritePID: %v", err)
	}
	pid, err := ReadPID(dir)
	if err != nil {
		t.Fatalf("ReadPID: %v", err)
	}
	if pid != 12345 {
		t.Fatalf("pid = %d, want 12345", pid)
	}

	if err := RemovePID(dir); err != nil {
		t.Fatalf("RemovePID: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("pidfile still exists after removal: %v", err)
	}
}

func TestIsRunning(t *testing.T) {
	if !IsRunning(os.Getpid()) {
		t.Fatal("IsRunning(current PID) = false, want true")
	}
	const missing = 2147483647
	if IsRunning(missing) {
		t.Fatalf("IsRunning(%d) = true, want false", missing)
	}
}

func TestPIDFilePath(t *testing.T) {
	if got := PIDFilePath("/tmp/test-dir"); got != filepath.Join("/tmp/test-dir", "gatego-proxy.pid") {
		t.Fatalf("PIDFilePath = %q", got)
	}
}

func TestReadPIDInvalid(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(PIDFilePath(dir), []byte("not-a-pid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPID(dir); err == nil {
		t.Fatal("ReadPID accepted invalid contents")
	}
}

func TestRemovePIDMissingIsNotError(t *testing.T) {
	if err := RemovePID(t.TempDir()); err != nil {
		t.Fatalf("RemovePID on missing file: %v", err)
	}
}

func TestWritePIDCreatesReadableContents(t *testing.T) {
	dir := t.TempDir()
	if err := WritePID(dir, 42); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(PIDFilePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != strconv.Itoa(42) {
		t.Fatalf("content = %q, want %q", raw, "42")
	}
}

func TestIsRunningZeroIsFalse(t *testing.T) {
	if IsRunning(0) {
		t.Fatal("IsRunning(0) = true, want false")
	}
}
