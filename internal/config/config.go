package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
)

// Settings holds persisted defaults used by the CUPS/AppSocket (:9100) bridge and Web Studio.
type Settings struct {
	DevicePrefix string  `json:"device_prefix"`
	Density      int     `json:"density"`
	Dither       string  `json:"dither"`
	Gamma        float64 `json:"gamma"`
	FeedMM       float64 `json:"feed_mm"`
	TrimBlank    bool    `json:"trim_blank"`
}

func Default() Settings {
	return Settings{
		DevicePrefix: proto.DefaultNamePrefix,
		Density:      proto.DefaultDensity,
		Dither:       "atkinson",
		Gamma:        proto.DefaultGamma,
		FeedMM:       proto.DefaultFeedMM,
		TrimBlank:    true,
	}
}

type Store struct {
	mu   sync.RWMutex
	path string
	cur  Settings
}

func NewStore() *Store {
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, ".config", "wp9516", "config.json")
	s := &Store{path: path, cur: Default()}
	s.load()
	return s
}

func (s *Store) load() {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err == nil {
		s.cur = sanitize(cfg)
	}
}

func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

func (s *Store) Update(next Settings) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur = sanitize(next)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return s.cur, err
	}
	b, err := json.MarshalIndent(s.cur, "", "  ")
	if err != nil {
		return s.cur, err
	}
	return s.cur, os.WriteFile(s.path, b, 0o644)
}

func sanitize(c Settings) Settings {
	if c.DevicePrefix == "" {
		c.DevicePrefix = proto.DefaultNamePrefix
	}
	if c.Density < 8 || c.Density > 60 {
		c.Density = proto.DefaultDensity
	}
	switch c.Dither {
	case "atkinson", "floyd", "bayer", "threshold":
	default:
		c.Dither = "atkinson"
	}
	if c.Gamma < 0.5 || c.Gamma > 3.5 {
		c.Gamma = proto.DefaultGamma
	}
	if c.FeedMM < 0 || c.FeedMM > 40 {
		c.FeedMM = proto.DefaultFeedMM
	}
	return c
}
