package state

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"ranka/internal/domain/fleet"
)

func TestSystemsFile(t *testing.T) {
	dir := t.TempDir()
	file := SystemsFile(filepath.Join(dir, "systems.json"))
	if systems, err := file.Load(); err != nil || len(systems) != 0 {
		t.Errorf("Load before any Save = %v, %v", systems, err)
	}
	for _, want := range []fleet.Systems{{"ada": "/nix/store/old"}, {"ada": "/nix/store/new", "machado": "/nix/store/other"}} {
		if err := file.Save(want); err != nil {
			t.Fatal(err)
		}
		if got, err := file.Load(); err != nil || !maps.Equal(got, want) {
			t.Errorf("Load = %v, %v, want %v", got, err, want)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("Save left %v behind", entries)
	}
}

func TestSystemsFileFailures(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken")
	if err := os.WriteFile(broken, []byte("Dom Casmurro"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{broken, dir} {
		if _, err := SystemsFile(path).Load(); err == nil {
			t.Errorf("Load of %s gave no error", path)
		}
	}
	for _, path := range []string{dir, filepath.Join(dir, "missing", "systems.json")} {
		if err := SystemsFile(path).Save(nil); err == nil {
			t.Errorf("Save to %s gave no error", path)
		}
	}
}
