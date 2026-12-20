package presets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "presets.json"))
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	want := DefaultPresets()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}

	got[0].Speeds[0] = 99
	again, err := store.Load()
	if err != nil {
		t.Fatalf("second Load() error = %v", err)
	}
	if again[0].Speeds[0] != 15 {
		t.Errorf("defaults were mutated across Load calls: %+v", again)
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	store := NewStore(path)
	want := []Preset{
		{Name: "Quiet", Speeds: []int{20}},
		{Name: "Per Fan", Speeds: []int{20, 50, 100}},
	}

	if err := store.Save(want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "presets.json" {
		t.Errorf("directory entries = %v, want only presets.json", entries)
	}
}

func TestSaveWritesExpectedJSONShape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	store := NewStore(path)
	if err := store.Save([]Preset{{Name: "Quiet", Speeds: []int{20}}}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !strings.Contains(string(data), `"name": "Quiet"`) {
		t.Errorf("file = %s, want lowercase name field", data)
	}
	if !strings.Contains(string(data), `"speeds": [`) {
		t.Errorf("file = %s, want speeds array", data)
	}
}

func TestSaveEmptyList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	store := NewStore(path)
	if err := store.Save(nil); err != nil {
		t.Fatalf("Save(nil) error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if strings.TrimSpace(string(data)) != "[]" {
		t.Errorf("file = %q, want []", data)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("Load() = %#v, want empty non-nil slice", got)
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	store := NewStore(path)

	_, err := store.Load()
	if err == nil || !strings.Contains(err.Error(), "decode presets file") {
		t.Fatalf("Load() error = %v, want decode error", err)
	}
}

func TestLoadNullBecomesEmptyList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	if err := os.WriteFile(path, []byte("null"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	store := NewStore(path)

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("Load() = %#v, want empty non-nil slice", got)
	}
}

func TestSaveErrorsWhenDirectoryMissing(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "missing", "presets.json"))
	if err := store.Save(DefaultPresets()); err == nil {
		t.Fatal("Save() error = nil, want error for missing directory")
	}
}

func TestDefaultsJSON(t *testing.T) {
	data, err := json.Marshal(DefaultPresets())
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if len(decoded) != 3 {
		t.Errorf("default presets count = %d, want 3", len(decoded))
	}
}
