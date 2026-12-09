package sample

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// RegistryFile is the file in the data folder that names the sample
// household.
const RegistryFile = "sample.json"

// Registry remembers which household is the sample, in a small file next to
// the household files. The mark is not inside the household file on purpose:
// a copy of the sample, or one of its backups restored as a new household, is
// the person's own household, and "Start the sample over" must never replace
// it. A backup restored in place keeps the household's id, so it stays the
// sample.
type Registry struct {
	path string
}

// NewRegistry returns the registry of a data folder.
func NewRegistry(dataDir string) *Registry {
	return &Registry{path: filepath.Join(dataDir, RegistryFile)}
}

type registryBody struct {
	Household string `json:"household"`
}

// ID returns the id of the sample household, "" when none was made.
func (r *Registry) ID() (string, error) {
	b, err := os.ReadFile(r.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", RegistryFile, err)
	}
	var body registryBody
	if err := json.Unmarshal(b, &body); err != nil {
		// A damaged file names no household: a new sample is made and the
		// file is written again.
		return "", nil
	}
	return body.Household, nil
}

// Is reports whether hid is the sample household.
func (r *Registry) Is(hid string) (bool, error) {
	id, err := r.ID()
	return err == nil && id != "" && id == hid, err
}

// Set records hid as the sample household. The file is private to the user
// and replaced in one step, so a stop halfway never leaves half a file.
func (r *Registry) Set(hid string) error {
	b, err := json.Marshal(registryBody{Household: hid})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.path), "."+RegistryFile+"-*.tmp")
	if err != nil {
		return fmt.Errorf("write %s: %w", RegistryFile, err)
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(b, '\n'))
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(name, 0o600)
	}
	if werr == nil {
		werr = os.Rename(name, r.path)
	}
	if werr != nil {
		os.Remove(name)
		return fmt.Errorf("write %s: %w", RegistryFile, werr)
	}
	return nil
}
