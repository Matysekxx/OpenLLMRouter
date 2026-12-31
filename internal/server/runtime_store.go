package server

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// ProviderOverride stores user-managed provider toggles and keys configured via
// the local Alpine.js dashboard. Keys are stored only in private runtime.json
// (mode 0600) and are never returned in HTTP responses.
type ProviderOverride struct {
	Enabled *bool  `json:"enabled,omitempty"`
	APIKey  string `json:"api_key,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
}

// RoutingPolicy controls how the virtual "auto" router selects free models.
type RoutingPolicy struct {
	Mode           string   `json:"mode"`                      // "best" (default), "fast", "custom"
	DisabledModels []string `json:"disabled_models,omitempty"` // canonical IDs excluded from auto
	PinnedModels   []string `json:"pinned_models,omitempty"`   // ordered canonical IDs tried first
}

type runtimeData struct {
	Version     int                         `json:"version"`
	Providers   map[string]ProviderOverride `json:"providers"`
	Routing     RoutingPolicy               `json:"routing"`
	CustomModes []AutoMode                  `json:"custom_modes,omitempty"`
}

type runtimeStore struct {
	mu   sync.Mutex
	path string
	data runtimeData
}

func openRuntimeStore(dir string) (*runtimeStore, error) {
	s := &runtimeStore{
		path: filepath.Join(dir, "runtime.json"),
		data: runtimeData{
			Version:   1,
			Providers: map[string]ProviderOverride{},
			Routing:   RoutingPolicy{Mode: "best"},
		},
	}
	f, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() > 4<<20 {
		return nil, errors.New("invalid runtime state size")
	}
	d := json.NewDecoder(f)
	if err := d.Decode(&s.data); err != nil {
		return nil, errors.New("invalid runtime state json")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("trailing runtime state data")
	}
	if s.data.Providers == nil {
		s.data.Providers = map[string]ProviderOverride{}
	}
	if s.data.Routing.Mode != "best" && s.data.Routing.Mode != "fast" && s.data.Routing.Mode != "custom" {
		s.data.Routing.Mode = "best"
	}
	return s, nil
}

func (s *runtimeStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".runtime-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err == nil {
		err = ce
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}

func (s *runtimeStore) getProvider(id string) (ProviderOverride, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ov, ok := s.data.Providers[id]
	return ov, ok
}

func (s *runtimeStore) setProvider(id string, update func(*ProviderOverride)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ov := s.data.Providers[id]
	update(&ov)
	s.data.Providers[id] = ov
	return s.saveLocked()
}

func (s *runtimeStore) routing() RoutingPolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return RoutingPolicy{
		Mode:           s.data.Routing.Mode,
		DisabledModels: slices.Clone(s.data.Routing.DisabledModels),
		PinnedModels:   slices.Clone(s.data.Routing.PinnedModels),
	}
}

func (s *runtimeStore) setRouting(p RoutingPolicy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Mode != "best" && p.Mode != "fast" && p.Mode != "custom" {
		p.Mode = "best"
	}
	// Deduplicate slices
	p.DisabledModels = dedupeStrings(p.DisabledModels, 4096)
	p.PinnedModels = dedupeStrings(p.PinnedModels, 128)
	s.data.Routing = p
	return s.saveLocked()
}

func (s *runtimeStore) customModes() []AutoMode {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AutoMode, len(s.data.CustomModes))
	for i, m := range s.data.CustomModes {
		out[i] = cloneAutoMode(m)
	}
	return out
}

func (s *runtimeStore) upsertCustomMode(m AutoMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m.Builtin = false
	for i := range s.data.CustomModes {
		if s.data.CustomModes[i].ID == m.ID {
			s.data.CustomModes[i] = cloneAutoMode(m)
			return s.saveLocked()
		}
	}
	s.data.CustomModes = append(s.data.CustomModes, cloneAutoMode(m))
	return s.saveLocked()
}

func (s *runtimeStore) deleteCustomMode(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.CustomModes {
		if s.data.CustomModes[i].ID == id {
			s.data.CustomModes = append(s.data.CustomModes[:i], s.data.CustomModes[i+1:]...)
			return true, s.saveLocked()
		}
	}
	return false, nil
}

func dedupeStrings(in []string, max int) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" || len(v) > 512 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
		if len(out) >= max {
			break
		}
	}
	return out
}
