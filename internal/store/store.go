// Package store keeps the user's settings and the capability cache on disk.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

// Config holds the user's settings.
type Config struct {
	SigningKey string            `json:"signingKey,omitempty"` // hex udp_signing_key
	Names      map[string]string `json:"names,omitempty"`      // device names by MAC
}

// WithKey returns a copy using key, or no key if it's empty.
func (c Config) WithKey(key string) Config {
	c.SigningKey = key
	return c
}

// WithName returns a copy where the device is called name, or has no name if it's empty.
func (c Config) WithName(mac, name string) Config {
	names := maps.Clone(c.Names)
	if names == nil {
		names = map[string]string{}
	}
	if name == "" {
		delete(names, mac)
	} else {
		names[mac] = name
	}
	c.Names = names
	return c
}

// Store locates the files. Paths are created when first written.
type Store struct {
	ConfigFile string
	CacheDir   string
}

// Default returns the store in the user's standard config and cache directories.
func Default() (Store, error) {
	config, configErr := os.UserConfigDir()
	cache, cacheErr := os.UserCacheDir()
	return Store{
		ConfigFile: filepath.Join(config, "owl", "config.json"),
		CacheDir:   filepath.Join(cache, "owl"),
	}, errors.Join(configErr, cacheErr)
}

// LoadConfig reads the settings, which are empty if none were saved.
func (s Store) LoadConfig() (Config, error) {
	var config Config
	data, err := os.ReadFile(s.ConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, fmt.Errorf("%s: %w", s.ConfigFile, err)
	}
	return config, nil
}

// SaveConfig writes the settings, readable only by the user since they include the key.
func (s Store) SaveConfig(config Config) error { return writeJSON(s.ConfigFile, config) }

// CachedCaps returns the capabilities last saved for a device, or nil. An unreadable cache
// counts as empty, since it can be rebuilt.
func (s Store) CachedCaps(mac string) *wiz.Capabilities {
	data, err := os.ReadFile(s.capsFile(mac))
	if err != nil {
		return nil
	}
	var caps wiz.Capabilities
	if json.Unmarshal(data, &caps) != nil || caps.Class == "" {
		return nil
	}
	return &caps
}

// CacheCaps saves a device's capabilities. Each device has its own file, so devices can be
// saved concurrently.
func (s Store) CacheCaps(mac string, caps wiz.Capabilities) error {
	return writeJSON(s.capsFile(mac), caps)
}

func (s Store) capsFile(mac string) string { return filepath.Join(s.CacheDir, mac+".json") }

// writeJSON replaces a file in one step, so an interrupted write can't corrupt it.
func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // fails harmlessly once renamed
	_, writeErr := temp.Write(append(data, '\n'))
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
