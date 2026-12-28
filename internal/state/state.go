// Package state stores the small amount of manager state that is not part of
// the Xray configuration: the public address and geo-source selection.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Settings is persisted as JSON.
type Settings struct {
	PublicHost      string   `json:"public_host,omitempty"`
	GeoSource       string   `json:"geo_source,omitempty"`
	GeoIPURL        string   `json:"geoip_url,omitempty"`
	GeoSiteURL      string   `json:"geosite_url,omitempty"`
	Repository      string   `json:"repository,omitempty"`
	UFWManagedPorts []string `json:"ufw_managed_ports,omitempty"`
}

// Defaults returns the default settings.
func Defaults() Settings {
	return Settings{GeoSource: "loyalsoldier"}
}

// Store is a tiny atomic JSON store.
type Store struct {
	mu   sync.Mutex
	path string
}

// Open loads the store. A missing file yields default settings and is created
// lazily on the first write.
func Open(path string) (*Store, error) {
	return &Store{path: path}, nil
}

// Get returns a copy of the current settings.
func (s *Store) Get() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings, err := s.loadLocked()
	if err != nil {
		return Settings{}, err
	}
	if settings.GeoSource == "" {
		settings.GeoSource = "loyalsoldier"
	}
	return settings, nil
}

// Update applies a mutation and atomically writes the result.
func (s *Store) Update(change func(*Settings) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings, err := s.loadLocked()
	if err != nil {
		return err
	}
	if change != nil {
		if err := change(&settings); err != nil {
			return err
		}
	}
	return s.saveLocked(settings)
}

func (s *Store) loadLocked() (Settings, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Defaults(), nil
		}
		return Settings{}, err
	}
	settings := Defaults()
	if len(data) == 0 {
		return settings, nil
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return Settings{}, fmt.Errorf("разбор %s: %w", s.path, err)
	}
	if settings.GeoSource == "" {
		settings.GeoSource = "loyalsoldier"
	}
	return settings, nil
}

func (s *Store) saveLocked(settings Settings) error {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}
