package telegram

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// groupAllowStore persists dynamically activated Telegram group chat IDs in a small JSON file.
// An empty path keeps state in memory only (useful in tests).
type groupAllowStore struct {
	path   string
	mu     sync.RWMutex
	groups map[string]bool
}

func newGroupAllowStore(path string) *groupAllowStore {
	s := &groupAllowStore{
		path:   path,
		groups: make(map[string]bool),
	}
	s.load()
	return s
}

func (s *groupAllowStore) load() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var ids []string
	if json.Unmarshal(data, &ids) != nil {
		return
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			s.groups[id] = true
		}
	}
}

func (s *groupAllowStore) Has(chatID int64) bool {
	if s == nil {
		return false
	}
	key := strconv.FormatInt(chatID, 10)
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.groups[key]
}

func (s *groupAllowStore) Add(chatID int64) (bool, error) {
	if s == nil {
		return false, nil
	}
	key := strconv.FormatInt(chatID, 10)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groups[key] {
		return false, nil
	}
	s.groups[key] = true
	if err := s.saveLocked(); err != nil {
		delete(s.groups, key)
		return false, err
	}
	return true, nil
}

func (s *groupAllowStore) Remove(chatID int64) (bool, error) {
	if s == nil {
		return false, nil
	}
	key := strconv.FormatInt(chatID, 10)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.groups[key] {
		return false, nil
	}
	delete(s.groups, key)
	if err := s.saveLocked(); err != nil {
		s.groups[key] = true
		return false, err
	}
	return true, nil
}

func (s *groupAllowStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	ids := make([]string, 0, len(s.groups))
	for id := range s.groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
