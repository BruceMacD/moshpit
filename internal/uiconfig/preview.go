package uiconfig

import (
	_ "embed"
	"errors"
	"io"
	"os"
	"path/filepath"
)

//go:embed guide.md
var Guide string

//go:embed example.json
var Example string

const MaxBytes = 64 << 10

var errTooLarge = errors.New("UI configuration exceeds 64 KiB")

func Path() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".moshpit", "ui.json"), nil
}

func PreviewPath(path string) string {
	return filepath.Join(filepath.Dir(path), "ui.preview.json")
}

func Read(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if len(data) > MaxBytes {
		return nil, errTooLarge
	}
	return data, err
}

func ReadFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular UI configuration file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Read(f)
}

// Only return a valid, bounded configuration to tools. Absence means defaults.
func Saved(path string) ([]byte, error) {
	data, err := ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []byte("{}\n"), nil
	}
	if err != nil {
		return nil, err
	}
	if _, err = Parse(data, Palette{}); err != nil {
		return nil, err
	}
	return data, nil
}

// Preview never replaces the user's saved file or a pending proposal.
// A running TUI handles the explicit Keep action.
func Preview(path string, data []byte) error {
	if _, err := Parse(data, Palette{}); err != nil {
		return err
	}
	err := Install(PreviewPath(path), data)
	if errors.Is(err, os.ErrExist) {
		return errors.New("a UI preview is already open. Keep or revert it first")
	}
	return err
}

func Revert(path string) error {
	err := os.Remove(PreviewPath(path))
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no pending UI preview")
	}
	return err
}
