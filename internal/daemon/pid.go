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

const (
	pidfileName  = "gatego-proxy.pid"
	identityName = "gatego-proxy.identity"
	lockfileName = "gatego-proxy.lock"
)

// ProcessInfo identifies a process instance. StartTime is the Linux
// /proc/<pid>/stat field 22 (clock ticks since boot); it prevents a recycled
// PID from being mistaken for the original daemon.
type ProcessInfo struct {
	PID       int
	StartTime uint64
}

// PIDFilePath returns the pidfile path for the given configuration directory.
func PIDFilePath(dir string) string {
	return filepath.Join(dir, pidfileName)
}

func identityFilePath(dir string) string {
	return filepath.Join(dir, identityName)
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

// WriteInfo stores info's pid and start time. It replaces the pidfile so
// readers that only need a PID keep working.
func WriteInfo(dir string, info ProcessInfo) error {
	if info.PID <= 0 {
		return fmt.Errorf("invalid pid %d", info.PID)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(identityFilePath(dir), []byte(fmt.Sprintf("%d %d\n", info.PID, info.StartTime)), 0o644); err != nil {
		return err
	}
	return WritePID(dir, info.PID)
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

// ReadInfo loads the full process identity from dir.
func ReadInfo(dir string) (ProcessInfo, error) {
	raw, err := os.ReadFile(identityFilePath(dir))
	if err != nil {
		return ProcessInfo{}, err
	}
	fields := strings.Fields(string(raw))
	if len(fields) != 2 {
		return ProcessInfo{}, fmt.Errorf("invalid identity file %q", identityFilePath(dir))
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 {
		return ProcessInfo{}, fmt.Errorf("invalid identity pid in %q", identityFilePath(dir))
	}
	start, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return ProcessInfo{}, fmt.Errorf("invalid start time in %q: %w", identityFilePath(dir), err)
	}
	return ProcessInfo{PID: pid, StartTime: start}, nil
}

// CurrentProcessInfo returns the identity of the calling process.
func CurrentProcessInfo() (ProcessInfo, error) {
	return processInfoFor(os.Getpid())
}

// InfoForPID returns the process identity for an existing pid.
func InfoForPID(pid int) (ProcessInfo, error) {
	return processInfoFor(pid)
}

func processInfoFor(pid int) (ProcessInfo, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ProcessInfo{}, err
	}
	// Field 2 is the command name in parentheses and may itself contain
	// spaces or ')'. Find the last ')' to locate the remaining fields.
	close := strings.LastIndexByte(string(data), ')')
	if close < 0 {
		return ProcessInfo{}, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	rest := strings.TrimSpace(string(data[close+1:]))
	fields := strings.Fields(rest)
	// After ')' the first field is state; starttime is field 22 overall,
	// which is index 19 in the remainder (22 - 3).
	if len(fields) < 20 {
		return ProcessInfo{}, fmt.Errorf("short /proc/%d/stat", pid)
	}
	start, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return ProcessInfo{}, fmt.Errorf("parse /proc/%d/stat starttime: %w", pid, err)
	}
	return ProcessInfo{PID: pid, StartTime: start}, nil
}

// Matches reports whether info and other identify the same process instance.
func Matches(a, b ProcessInfo) bool {
	return a.PID > 0 && a.PID == b.PID && a.StartTime == b.StartTime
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

// IsRunningInfo reports whether the exact process instance described by info
// is still alive. A PID that has been recycled will not match.
func IsRunningInfo(info ProcessInfo) bool {
	if !IsRunning(info.PID) {
		return false
	}
	current, err := processInfoFor(info.PID)
	if err != nil {
		return false
	}
	return Matches(info, current)
}

// RemovePID deletes the pidfile in dir. A missing pidfile is not an error.
func RemovePID(dir string) error {
	err := os.Remove(PIDFilePath(dir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// RemoveInfo removes both the pidfile and identity file.
func RemoveInfo(dir string) error {
	if err := RemovePID(dir); err != nil {
		return err
	}
	err := os.Remove(identityFilePath(dir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Lock is an exclusive lock on the daemon lifecycle in a config directory.
type Lock struct {
	path string
	file *os.File
}

// Path returns the lock file path.
func (l *Lock) Path() string { return l.path }

// Close releases and removes the lock file.
func (l *Lock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	err := l.file.Close()
	if removeErr := os.Remove(l.path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) && err == nil {
		err = removeErr
	}
	l.file = nil
	return err
}

// AcquireLock takes an exclusive lifecycle lock in dir, recording ownerPID.
// If an existing lock names a dead PID it is cleaned up; a lock naming a live
// PID is refused so two daemon calls cannot fork concurrently.
func AcquireLock(dir string, ownerPID int) (*Lock, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, lockfileName)
	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			if _, err := fmt.Fprintln(file, ownerPID); err != nil {
				_ = file.Close()
				_ = os.Remove(path)
				return nil, err
			}
			return &Lock{path: path, file: file}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, fmt.Errorf("read lock %q: %w", path, readErr)
		}
		pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
		if parseErr != nil || pid <= 0 {
			return nil, fmt.Errorf("lock %q has invalid pid %q", path, strings.TrimSpace(string(raw)))
		}
		if IsRunning(pid) {
			return nil, fmt.Errorf("daemon lifecycle lock held by pid %d", pid)
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
}
