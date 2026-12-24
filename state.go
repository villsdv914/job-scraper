package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type SeenEntry struct {
	First string `json:"first"`
	Last  string `json:"last"`
	Title string `json:"title,omitempty"`
}

type State struct {
	Seen map[string]SeenEntry `json:"seen"`
}

func loadState(path string) (*State, error) {
	s := &State{Seen: map[string]SeenEntry{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if s.Seen == nil {
		s.Seen = map[string]SeenEntry{}
	}
	return s, nil
}

func (s *State) save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// prune drops entries not seen for the given number of days.
func (s *State) prune(now time.Time, days int) {
	cut := now.AddDate(0, 0, -days).Format("2006-01-02")
	for k, v := range s.Seen {
		if v.Last < cut {
			delete(s.Seen, k)
		}
	}
}
