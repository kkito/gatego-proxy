package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func newTestManager(t *testing.T, onChange func(*Config)) (*ConfigManager, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	m, err := NewManager(path, onChange)
	if err != nil {
		t.Fatalf("NewManager(%q) error: %v", path, err)
	}
	return m, path
}

func TestNewManagerCreatesDefaultConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	m, err := NewManager(path, nil)
	if err != nil {
		t.Fatalf("NewManager(%q) error: %v", path, err)
	}
	if got := m.Path(); got != path {
		t.Fatalf("Path() = %q, want %q", got, path)
	}

	want := DefaultConfig()
	if onDisk, err := Load(path); err != nil || !reflect.DeepEqual(onDisk, want) {
		t.Fatalf("Load(%q) = %#v, err %v, want %#v", path, onDisk, err, want)
	}
	if got := m.GetConfig(); !reflect.DeepEqual(got, want) {
		t.Fatalf("GetConfig() = %#v, want %#v", got, want)
	}
}

func TestNewManagerLoadsExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := DefaultConfig()
	want.Listen = ":8080"
	if err := Save(path, want); err != nil {
		t.Fatalf("Save(%q) error: %v", path, err)
	}

	m, err := NewManager(path, nil)
	if err != nil {
		t.Fatalf("NewManager(%q) error: %v", path, err)
	}
	if got := m.GetConfig(); !reflect.DeepEqual(got, want) {
		t.Fatalf("GetConfig() = %#v, want %#v", got, want)
	}
}

func TestMutatePersistsAndUpdatesConfig(t *testing.T) {
	var changes atomic.Int64
	m, path := newTestManager(t, func(*Config) { changes.Add(1) })

	route := &Route{
		ID: "r_added", Domain: "added.local", Target: "127.0.0.1:3000",
		Scheme: "http", Enabled: true,
	}
	if err := m.Mutate(func(cfg *Config) error {
		cfg.Routes = append(cfg.Routes, route)
		return nil
	}); err != nil {
		t.Fatalf("Mutate error: %v", err)
	}

	inMemory := m.GetConfig()
	if len(inMemory.Routes) != 1 || inMemory.Routes[0].ID != "r_added" {
		t.Fatalf("GetConfig() routes = %#v, want one r_added route", inMemory.Routes)
	}
	onDisk, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}
	if !reflect.DeepEqual(onDisk, inMemory) {
		t.Fatalf("on-disk config = %#v, want %#v", onDisk, inMemory)
	}
	if got := changes.Load(); got != 1 {
		t.Fatalf("onChange called %d times, want 1", got)
	}

	// GetConfig must return a deep clone so callers cannot mutate state.
	inMemory.Routes[0].ID = "tampered"
	if got := m.GetConfig().Routes[0].ID; got != "r_added" {
		t.Fatalf("GetConfig() returned shared state: route ID = %q, want r_added", got)
	}
}

func TestMutateCallbackErrorLeavesStateUntouched(t *testing.T) {
	var changes atomic.Int64
	m, path := newTestManager(t, func(*Config) { changes.Add(1) })

	beforeMem := m.GetConfig()
	beforeDisk, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}
	sentinel := errors.New("callback failed")
	if err := m.Mutate(func(cfg *Config) error {
		cfg.Routes = append(cfg.Routes, &Route{ID: "bad"})
		return sentinel
	}); !errors.Is(err, sentinel) {
		t.Fatalf("Mutate error = %v, want %v", err, sentinel)
	}
	if got := m.GetConfig(); !reflect.DeepEqual(got, beforeMem) {
		t.Fatalf("GetConfig() after failed Mutate = %#v, want %#v", got, beforeMem)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, beforeDisk) {
		t.Fatalf("on-disk config after failed Mutate = %#v, err %v, want %#v", got, err, beforeDisk)
	}
	if got := changes.Load(); got != 0 {
		t.Fatalf("onChange called %d times on failure, want 0", got)
	}
}

func TestApplyInvalidConfigPreservesMemoryFileAndSkipsOnChange(t *testing.T) {
	var changes atomic.Int64
	m, path := newTestManager(t, func(*Config) { changes.Add(1) })

	beforeMem := m.GetConfig()
	beforeDisk, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}
	invalid := DefaultConfig()
	invalid.Routes = []*Route{{ID: "bad", Domain: "", Target: "127.0.0.1:3000", Scheme: "http"}}
	if err := m.Apply(invalid); err == nil {
		t.Fatal("Apply(invalid) error = nil, want validation error")
	}
	if got := m.GetConfig(); !reflect.DeepEqual(got, beforeMem) {
		t.Fatalf("GetConfig() after invalid Apply = %#v, want %#v", got, beforeMem)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, beforeDisk) {
		t.Fatalf("on-disk config after invalid Apply = %#v, err %v, want %#v", got, err, beforeDisk)
	}
	if got := changes.Load(); got != 0 {
		t.Fatalf("onChange called %d times on invalid Apply, want 0", got)
	}
}

func TestApplyValidateBeforeSave(t *testing.T) {
	// Invalid route data must be rejected by Validate before Save runs,
	// so the on-disk config never receives the invalid data.
	m, path := newTestManager(t, nil)
	invalid := DefaultConfig()
	invalid.Routes = []*Route{{ID: "bad", Domain: "", Target: "127.0.0.1:3000", Scheme: "http"}}
	if err := m.Apply(invalid); err == nil {
		t.Fatal("Apply(invalid) error = nil, want validation error")
	}
	if got, err := Load(path); err != nil || len(got.Routes) != 0 {
		t.Fatalf("unexpected on-disk config %#v, err %v", got, err)
	}
}

func TestApplyNilConfigPreservesState(t *testing.T) {
	var changes atomic.Int64
	m, path := newTestManager(t, func(*Config) { changes.Add(1) })
	beforeMem := m.GetConfig()
	if err := m.Apply(nil); err == nil {
		t.Fatal("Apply(nil) error = nil, want error")
	}
	if got := m.GetConfig(); !reflect.DeepEqual(got, beforeMem) {
		t.Fatalf("GetConfig() after Apply(nil) = %#v, want %#v", got, beforeMem)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, beforeMem) {
		t.Fatalf("on-disk config after Apply(nil) = %#v, err %v", got, err)
	}
	if got := changes.Load(); got != 0 {
		t.Fatalf("onChange called %d times on Apply(nil), want 0", got)
	}
}

func TestOnChangeReceivesConfigMatchingFile(t *testing.T) {
	var mu sync.Mutex
	var got *Config
	m, path := newTestManager(t, func(cfg *Config) {
		mu.Lock()
		defer mu.Unlock()
		got = Clone(cfg)
	})

	cfg := DefaultConfig()
	cfg.Routes = []*Route{{
		ID: "r_sync", Name: "sync", Domain: "sync.local", Target: "127.0.0.1:9000",
		Scheme: "https", Enabled: true,
	}}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("Apply error: %v", err)
	}

	mu.Lock()
	notified := got
	mu.Unlock()
	if notified == nil {
		t.Fatal("onChange was not called")
	}
	onDisk, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%q) error: %v", path, err)
	}
	if !reflect.DeepEqual(notified, onDisk) {
		t.Fatalf("onChange config = %#v, on-disk config = %#v", notified, onDisk)
	}
}

func TestOnChangeConfigIsIndependentOfState(t *testing.T) {
	m, _ := newTestManager(t, func(cfg *Config) {
		// A misbehaving callback must not be able to mutate manager state.
		cfg.Routes = append(cfg.Routes, &Route{ID: "injected"})
	})
	if err := m.Mutate(func(cfg *Config) error {
		cfg.Routes = append(cfg.Routes, &Route{ID: "legit", Domain: "legit.local", Target: "127.0.0.1:3000", Scheme: "http"})
		return nil
	}); err != nil {
		t.Fatalf("Mutate error: %v", err)
	}
	if got := m.GetConfig().Routes; len(got) != 1 || got[0].ID != "legit" {
		t.Fatalf("routes after callback mutation = %#v, want only legit", got)
	}
}

func TestConcurrentMutateAndGetConfig(t *testing.T) {
	m, _ := newTestManager(t, nil)

	var wg sync.WaitGroup
	errs := make(chan error, 8*50)
	for w := 0; w < 8; w++ {
		wg.Add(2)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				id := fmt.Sprintf("r_%d_%d", worker, i)
				err := m.Mutate(func(cfg *Config) error {
					cfg.Routes = append(cfg.Routes, &Route{
						ID: id, Domain: id + ".local", Target: "127.0.0.1:3000", Scheme: "http",
					})
					return nil
				})
				if err != nil {
					errs <- err
				}
			}
		}(w)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				cfg := m.GetConfig()
				_ = Clone(cfg)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Mutate error: %v", err)
	}
	if got := len(m.GetConfig().Routes); got != 8*50 {
		t.Fatalf("final route count = %d, want %d", got, 8*50)
	}
	if _, err := os.Stat(m.Path()); err != nil {
		t.Fatalf("config file missing after concurrent Mutate: %v", err)
	}
}
