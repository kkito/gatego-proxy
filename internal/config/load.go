package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Load reads and decodes a JSON configuration file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	// Legacy configs written before HTTPS support must not start binding :443
	// on upgrade. An absent tlsListen key disables the HTTPS listener.
	if !strings.Contains(string(data), `"tlsListen"`) {
		cfg.TLSListen = ""
	}
	return cfg, nil
}
