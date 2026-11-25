// Package daemon manages the gatego-proxy pidfile and process liveness checks.
package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const pidfileName = "gatego-proxy.pid"

// PIDFilePath returns the pidfile path for the given configuration directory.
func PIDFilePath(dir string) string {
	return filepath.Join(dir, pidfileName)
}

// WritePID writes pid as the contents of the pidfile in dir.
func WritePID(dir string, pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(PIDFilePath(dir), []byte(strconv.Itoa(pid)+"\n"), 0o644)
}

// ReadPID reads and parses the pidfile in dir.
func ReadPID(dir string) (int, error) {
	raw, err := os.ReadFile(PIDFilePath(dir))
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, fmt.Errorf("invalid pidfile %q: %w", PIDFilePath(dir), err)
	}
	if pid <= 0 {
		return 0, fmt.Errorf("invalid pidfile %q: non-positive pid %d", PIDFilePath(dir), pid)
	}
	return pid, nil
}

// IsRunning reports whether a process with the given pid exists.
func IsRunning(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}

// RemovePID deletes the pidfile in dir. A missing pidfile is not an error.
func RemovePID(dir string) error {
	err := os.Remove(PIDFilePath(dir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
