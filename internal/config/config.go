// Package config stores the launcher settings in %APPDATA%\NSKMetro.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type Settings struct {
	GmodPath         string `json:"gmodPath"`     // "" = find automatically
	InstancePath     string `json:"instancePath"` // "" = <drive of GMod>\NSKMetro\game
	Windowed         bool   `json:"windowed"`
	Resolution       string `json:"resolution"` // "1920x1080" or ""
	NoVideo          bool   `json:"noVideo"`
	SingleMaxPlayers string `json:"singleMaxPlayers"`
	ExtraArgs        string `json:"extraArgs"`
	CloseOnLaunch    bool   `json:"closeOnLaunch"`
	ServerAddress    string `json:"serverAddress"` // "" = from the manifest
	Insecure         bool   `json:"insecure"`      // -insecure: never join VAC servers with the patched game
	ManifestURL      string `json:"manifestUrl"`   // "" = built-in URL
}

func Defaults() Settings {
	return Settings{NoVideo: true, SingleMaxPlayers: "1", Insecure: true}
}

var mu sync.Mutex

// Dir is %APPDATA%\NSKMetro (created on demand).
func Dir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(base, "NSKMetro")
	os.MkdirAll(d, 0o755)
	return d
}

func path() string { return filepath.Join(Dir(), "settings.json") }

func Load() Settings {
	mu.Lock()
	defer mu.Unlock()
	s := Defaults()
	if b, err := os.ReadFile(path()); err == nil {
		json.Unmarshal(b, &s)
	}
	if s.SingleMaxPlayers == "" {
		s.SingleMaxPlayers = "1"
	}
	return s
}

func Save(s Settings) error {
	mu.Lock()
	defer mu.Unlock()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path())
}

// Apply sets the fields named in patch (JSON names) from the UI.
func (s *Settings) Apply(patch map[string]any) error {
	cur, err := json.Marshal(s)
	if err != nil {
		return err
	}
	m := map[string]any{}
	json.Unmarshal(cur, &m)
	for k, v := range patch {
		if _, ok := m[k]; ok {
			m[k] = v
		}
	}
	b, _ := json.Marshal(m)
	return json.Unmarshal(b, s)
}
