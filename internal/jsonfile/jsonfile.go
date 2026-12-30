// Package jsonfile provides generic JSON file read/write.
package jsonfile

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Read reads and unmarshals a JSON file into T.
func Read[T any](path string) (*T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// Write marshals v as JSON and atomically writes it to path.
func Write[T any](path string, v T) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	WriteBytes(path, data)
}

// WriteBytes atomically writes data to path via a temp file and rename.
func WriteBytes(path string, data []byte) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".agyline-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
	}
}
