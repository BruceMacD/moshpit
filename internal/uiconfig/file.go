package uiconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func Defaults[T any](data []byte) T {
	var defaults T
	if err := Decode(data, &defaults); err != nil {
		panic(err)
	}
	return defaults
}

func Decode[T any](data []byte, p *T) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return err
	}
	if p == nil || len(bytes.TrimSpace(data[d.InputOffset():])) != 0 {
		return errors.New("expected a single JSON object")
	}
	return nil
}

// Publish a complete file without overwriting edits or exposing a partial
// configuration when two terminals start at once.
func Install(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func Load[T any](name string, data []byte, defaults T) (T, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return defaults, err
	}
	path := filepath.Join(home, ".moshpit", name)
	overrides, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := Install(path, data); !errors.Is(err, os.ErrExist) {
			return defaults, err
		}
		overrides, err = os.ReadFile(path)
	}
	if err != nil {
		return defaults, err
	}
	// Decode over a copy so omitted fields keep their defaults.
	if err := Decode(overrides, &defaults); err != nil {
		return defaults, fmt.Errorf("%s: %w", path, err)
	}
	return defaults, nil
}
