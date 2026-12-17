// Package localfile persists small, private JSON records with atomic replacement.
package localfile

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

func Read(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil {
		return err
	}
	if len(b) > 4<<20 {
		return errors.New("local record exceeds 4 MiB")
	}
	return json.Unmarshal(b, v)
}
func Save(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > 4<<20 {
		return errors.New("local record exceeds 4 MiB")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".breeze-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
