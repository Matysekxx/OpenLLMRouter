package server

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"openllmrouter/internal/core"
)

// Affinity stores only hashed reasoning item identifiers, never prompts,
// encrypted reasoning or response bodies. It is intentionally process-local.
type affinityEntry struct {
	provider, offering, model string
	expires                   time.Time
}
type affinityStore struct {
	mu    sync.Mutex
	items map[string]affinityEntry
}

func newAffinity() *affinityStore { return &affinityStore{items: map[string]affinityEntry{}} }
func reasoningKey(item object) string {
	if stringField(item, "type") != "reasoning" {
		return ""
	}
	id := stringField(item, "encrypted_content")
	if id == "" {
		id = stringField(item, "id")
	}
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}
func reasoningKeys(output any) []string {
	a := []string{}
	for _, v := range asArray(output) {
		if key := reasoningKey(asObject(v)); key != "" {
			a = append(a, key)
		}
	}
	return a
}
func (s *affinityStore) remember(keys []string, o core.Offering) {
	if len(keys) == 0 {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.items {
		if !v.expires.After(now) {
			delete(s.items, k)
		}
	}
	for _, k := range keys {
		if len(s.items) >= 4096 {
			var oldest string
			var when time.Time
			for id, v := range s.items {
				if oldest == "" || v.expires.Before(when) {
					oldest = id
					when = v.expires
				}
			}
			if oldest != "" {
				delete(s.items, oldest)
			}
		}
		s.items[k] = affinityEntry{o.ProviderID, o.ModelID, o.CanonicalID, now.Add(24 * time.Hour)}
	}
}
func (s *affinityStore) lookup(keys []string, model string) (preference, bool) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var p preference
	for _, k := range keys {
		v, ok := s.items[k]
		if !ok || !v.expires.After(now) || v.model != model {
			return preference{}, false
		}
		next := preference{v.provider, v.offering}
		if p.ProviderID != "" && p != next {
			return preference{}, false
		}
		p = next
	}
	return p, true
}
