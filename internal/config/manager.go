package config

import (
	"errors"
	"os"
	"sync"
)

// ConfigManager owns the persisted configuration and notifies callers when
// an applied change should trigger a router rebuild. It has no file watcher:
// all changes go through Apply or Mutate.
type ConfigManager struct {
	mu       sync.RWMutex
	path     string
	current  *Config
	onChange func(*Config)
}

// NewManager loads the configuration at path, writing DefaultConfig when the
// file does not exist. onChange is invoked after each successful Apply and
// receives the newly applied configuration; it may be nil.
func NewManager(path string, onChange func(*Config)) (*ConfigManager, error) {
	cfg, err := Load(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		cfg = DefaultConfig()
		if err := Save(path, cfg); err != nil {
			return nil, err
		}
	}
	return &ConfigManager{path: path, current: cfg, onChange: onChange}, nil
}

// GetConfig returns a deep clone of the current configuration.
func (m *ConfigManager) GetConfig() *Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return Clone(m.current)
}

// Live returns the current configuration pointer for read-only use by
// in-process components that must observe metadata updates immediately.
// Callers must not mutate the returned value; use Mutate or Apply instead.
func (m *ConfigManager) Live() *Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current
}

// Apply validates and persists cfg, then replaces the in-memory current
// configuration and notifies onChange. On any error neither the file nor the
// in-memory configuration changes, and onChange is not called.
func (m *ConfigManager) Apply(cfg *Config) error {
	m.mu.Lock()
	next, callback, err := m.applyLocked(cfg)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if callback != nil {
		callback(next)
	}
	return nil
}

// applyLocked performs Validate -> Save -> swap while m.mu is held. It returns
// an independent clone of the applied config plus the callback to invoke after
// the caller releases the lock.
func (m *ConfigManager) applyLocked(cfg *Config) (*Config, func(*Config), error) {
	if err := Validate(cfg); err != nil {
		return nil, nil, err
	}
	next := Clone(cfg)
	if err := Save(m.path, next); err != nil {
		return nil, nil, err
	}
	m.current = next
	return Clone(next), m.onChange, nil
}

// Mutate clones the current configuration, calls fn on the clone, and applies
// the result. The whole sequence is serialized so concurrent mutations do not
// overwrite each other. If fn returns an error, nothing is saved or changed.
func (m *ConfigManager) Mutate(fn func(*Config) error) error {
	m.mu.Lock()
	cfg := Clone(m.current)
	if err := fn(cfg); err != nil {
		m.mu.Unlock()
		return err
	}
	_, callback, err := m.applyLocked(cfg)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if callback != nil {
		callback(Clone(cfg))
	}
	return nil
}

// Path returns the path of the managed configuration file.
func (m *ConfigManager) Path() string {
	return m.path
}
