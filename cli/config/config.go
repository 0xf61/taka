package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const DefaultBind = "127.0.0.1:7654"

// Config stores non-root taka settings and hashed auth credentials.
type Config struct {
	Version      int               `json:"version"`
	Bind         string            `json:"bind,omitempty"`
	PasswordHash string            `json:"password_hash,omitempty"`
	TokenHash    string            `json:"token_hash,omitempty"`
	CookieSecret string            `json:"cookie_secret,omitempty"`
	CookieTTLSec int               `json:"cookie_ttl_sec,omitempty"`
	Wordlists    map[string]string `json:"wordlists,omitempty"` // hostPath -> containerPath
}

// Path returns ~/.config/taka/config.json (respecting XDG_CONFIG_HOME).
func Path() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "taka", "config.json"), nil
}

// Load reads config from disk, returning a zero Config if the file does not exist.
func Load() (Config, error) {
	p, err := Path()
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return Config{Version: 1, Bind: DefaultBind}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if cfg.Bind == "" {
		cfg.Bind = DefaultBind
	}
	return cfg, nil
}

// Save writes config atomically with 0600 permissions inside a 0700 directory.
func Save(cfg Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, "config.*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, p)
}

// EnsureCookieSecret populates or rotates cfg.CookieSecret using gen().
func EnsureCookieSecret(cfg *Config, rotate bool, gen func(int) (string, error)) error {
	if !rotate && len(cfg.CookieSecret) >= 16 {
		return nil
	}
	sec, err := gen(32)
	if err != nil {
		return err
	}
	cfg.CookieSecret = sec
	return nil
}
