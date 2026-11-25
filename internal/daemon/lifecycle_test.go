package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLockFileExclusive(t *testing.T) {
	dir := t.TempDir()
	lock, err := AcquireLock(dir, os.Getpid())
	if err != nil {
		t.Fatalf("AcquireLock: %v", err)
	}
	defer lock.Close()

	if _, err := os.Stat(lock.Path()); err != nil {
		t.Fatalf("lock file missing: %v", err)
	}
	if _, err := AcquireLock(dir, os.Getpid()); err == nil {
		t.Fatal("second AcquireLock succeeded while lock is held")
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lock.Path()); !os.IsNotExist(err) {
		t.Fatalf("lock file still present after Close: %v", err)
	}
}

func TestLockFileStaleCleanup(t *testing.T) {
	dir := t.TempDir()
	// Write a stale lock recording a PID that cannot exist.
	if err := os.WriteFile(filepath.Join(dir, lockfileName), []byte("2147483647\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := AcquireLock(dir, os.Getpid())
	if err != nil {
		t.Fatalf("AcquireLock with stale lock: %v", err)
	}
	_ = lock.Close()
}

func TestLockFileRejectsLiveForeignPID(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, lockfileName), []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// PID 1 exists on Linux; lock must not be stolen.
	if _, err := AcquireLock(dir, os.Getpid()); err == nil {
		t.Fatal("stole lock recorded for a live PID")
	}
}

func TestProcessIdentityRoundTrip(t *testing.T) {
	dir := t.TempDir()
	info, err := CurrentProcessInfo()
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteInfo(dir, info); err != nil {
		t.Fatal(err)
	}
	got, err := ReadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != info {
		t.Fatalf("identity = %+v, want %+v", got, info)
	}
	if !Matches(info, got) {
		t.Fatal("identical identities did not match")
	}
}

func TestProcessIdentityMismatch(t *testing.T) {
	base, err := CurrentProcessInfo()
	if err != nil {
		t.Fatal(err)
	}
	other := ProcessInfo{PID: base.PID, StartTime: base.StartTime + 1}
	if Matches(base, other) {
		t.Fatal("mismatched start time must not match")
	}
	other = ProcessInfo{PID: base.PID + 1, StartTime: base.StartTime}
	if Matches(base, other) {
		t.Fatal("mismatched PID must not match")
	}
}

func TestReadInfoMissingIsError(t *testing.T) {
	if _, err := ReadInfo(t.TempDir()); err == nil {
		t.Fatal("ReadInfo succeeded with no identity file")
	}
}

func TestActiveInfoReportsCurrentProcess(t *testing.T) {
	info, err := CurrentProcessInfo()
	if err != nil {
		t.Fatal(err)
	}
	if !IsRunningInfo(info) {
		t.Fatal("IsRunningInfo(current process) = false")
	}
	fake := ProcessInfo{PID: info.PID, StartTime: info.StartTime + 999999}
	if IsRunningInfo(fake) {
		t.Fatal("IsRunningInfo accepted a mismatched identity")
	}
}
