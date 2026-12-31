package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"ranka/internal/domain/fleet"
)

var _ fleet.SystemsRepository = SystemsFile("")

// SystemsFile is the path of the file that keeps the systems of the last
// update.
type SystemsFile string

func (f SystemsFile) Load() (fleet.Systems, error) {
	content, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var systems fleet.Systems
	if err := json.Unmarshal(content, &systems); err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", f, err)
	}
	return systems, nil
}

// Save replaces the file at once, so a crash never leaves half of it, and
// syncs its directory, so the new file outlasts a power cut too.
func (f SystemsFile) Save(systems fleet.Systems) error {
	content, err := json.Marshal(systems)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(string(f)), filepath.Base(string(f))+".*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(content)
	if err := errors.Join(err, temporary.Sync(), temporary.Close()); err != nil {
		return err
	}
	if err := os.Rename(temporary.Name(), string(f)); err != nil {
		return err
	}
	return syncDir(filepath.Dir(string(f)))
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
