package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// DefaultConfigPath returns the cross-platform settings file path using os.UserConfigDir().
func DefaultConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(base, "go-term", "settings.json"), nil
}

// Store manages thread-safe, atomic persistence of AppSettings.
type Store struct {
	mu       sync.RWMutex
	path     string
	settings AppSettings
}

// NewStore creates a Store backed by path (or DefaultConfigPath when empty).
func NewStore(path string) (*Store, error) {
	if path == "" {
		var err error
		path, err = DefaultConfigPath()
		if err != nil {
			return nil, err
		}
	}
	return &Store{
		path:     path,
		settings: DefaultAppSettings(),
	}, nil
}

// Path returns the filesystem path of the settings JSON file.
func (st *Store) Path() string {
	return st.path
}

// Load reads settings from disk, merging missing fields from defaults.
// A missing file is not an error; defaults are kept in memory.
func (st *Store) Load() (AppSettings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()

	defaults := DefaultAppSettings()
	data, err := os.ReadFile(st.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			st.settings = defaults
			return st.settings.Clone(), nil
		}
		return defaults, fmt.Errorf("read settings %s: %w", st.path, err)
	}

	// Merge top-level and default fields on top of defaults.
	merged := defaults
	var raw struct {
		Ports map[string]json.RawMessage `json:"ports"`
	}
	if err := json.Unmarshal(data, &merged); err != nil {
		return defaults, fmt.Errorf("parse settings %s: %w", st.path, err)
	}
	_ = json.Unmarshal(data, &raw)

	// Re-unmarshal each port profile onto a fresh DefaultPortProfile so omitted
	// boolean fields like DTR/RTS/AutoScroll/ANSIColors/ShowGrid keep defaults.
	merged.Ports = make(map[string]PortProfile, len(raw.Ports))
	for k, rawProfile := range raw.Ports {
		p := merged.Defaults.Clone()
		if err := json.Unmarshal(rawProfile, &p); err != nil {
			continue
		}
		p.Normalize()
		merged.Ports[k] = p
	}

	if merged.Version < 2 {
		merged.Defaults.Terminal.DirectTyping = true
		for k, p := range merged.Ports {
			p.Terminal.DirectTyping = true
			merged.Ports[k] = p
		}
		merged.Version = CurrentSchemaVersion
	}

	merged.Normalize()
	st.settings = merged
	return st.settings.Clone(), nil
}

// Get returns a deep copy of the current settings.
func (st *Store) Get() AppSettings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.settings.Clone()
}

// Save replaces and atomically persists settings.
func (st *Store) Save(s AppSettings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	s.Normalize()
	if err := st.writeAtomic(s); err != nil {
		return err
	}
	st.settings = s.Clone()
	return nil
}

// Update mutates settings under lock and atomically persists them.
func (st *Store) Update(fn func(*AppSettings)) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.settings.Clone()
	fn(&next)
	next.Normalize()
	if err := st.writeAtomic(next); err != nil {
		return err
	}
	st.settings = next
	return nil
}

// Reset restores DefaultAppSettings and saves them to disk.
func (st *Store) Reset() (AppSettings, error) {
	defaults := DefaultAppSettings()
	if err := st.Save(defaults); err != nil {
		return defaults, err
	}
	return defaults.Clone(), nil
}

// GetPortProfile returns the persisted profile for key, or Defaults if none is stored.
func (st *Store) GetPortProfile(key string) PortProfile {
	st.mu.RLock()
	defer st.mu.RUnlock()
	if p, ok := st.settings.Ports[key]; ok {
		return p.Clone()
	}
	return st.settings.Defaults.Clone()
}

// SavePortProfile updates and atomically persists a single port profile.
func (st *Store) SavePortProfile(key string, p PortProfile) error {
	return st.Update(func(s *AppSettings) {
		p.Normalize()
		if s.Ports == nil {
			s.Ports = make(map[string]PortProfile)
		}
		s.Ports[key] = p.Clone()
	})
}

func (st *Store) writeAtomic(s AppSettings) error {
	dir := filepath.Dir(st.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config dir %s: %w", dir, err)
	}

	payload, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	payload = append(payload, '\n')

	tmpPath := fmt.Sprintf("%s.tmp.%d", st.path, os.Getpid())
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open temp settings file: %w", err)
	}
	if _, err := f.Write(payload); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp settings file: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("sync temp settings file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp settings file: %w", err)
	}
	if err := os.Rename(tmpPath, st.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("commit settings file: %w", err)
	}
	return nil
}
