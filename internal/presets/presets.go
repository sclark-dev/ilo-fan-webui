// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package presets stores named fan speed presets in a JSON file.
package presets

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Preset is a named fan speed configuration.
// A single speed applies to all fans; multiple speeds map to fan order.
type Preset struct {
	Name   string `json:"name"`
	Speeds []int  `json:"speeds"`
}

// Store reads and writes presets at a fixed file path.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore creates a preset store that uses the given JSON file.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// DefaultPresets returns the built-in presets used when no file exists.
func DefaultPresets() []Preset {
	return []Preset{
		{Name: "Silent Mode", Speeds: []int{15}},
		{Name: "Normal Mode", Speeds: []int{50}},
		{Name: "Turbo Mode", Speeds: []int{100}},
	}
}

// Load reads presets from disk, or returns defaults if the file is missing.
func (s *Store) Load() ([]Preset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) load() ([]Preset, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultPresets(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read presets file: %w", err)
	}

	var list []Preset
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("decode presets file: %w", err)
	}
	if list == nil {
		list = []Preset{}
	}
	return list, nil
}

// Save writes presets to disk atomically.
func (s *Store) Save(list []Preset) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(list)
}

// Update loads presets, applies fn, and saves the result as one locked step.
func (s *Store) Update(fn func([]Preset) ([]Preset, error)) ([]Preset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.load()
	if err != nil {
		return nil, err
	}
	next, err := fn(current)
	if err != nil {
		return nil, err
	}
	if next == nil {
		next = []Preset{}
	}
	if err := s.save(next); err != nil {
		return nil, err
	}
	return next, nil
}

func (s *Store) save(list []Preset) error {
	if list == nil {
		list = []Preset{}
	}

	data, err := json.MarshalIndent(list, "", "    ")
	if err != nil {
		return fmt.Errorf("encode presets: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".presets-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary presets file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}

	if err := tmp.Chmod(0o644); err != nil {
		cleanup()
		return fmt.Errorf("set presets file permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write presets file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync presets file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close presets file: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace presets file: %w", err)
	}
	return nil
}
