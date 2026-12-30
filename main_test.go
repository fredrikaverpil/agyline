package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotateLog(t *testing.T) {
	t.Parallel()

	t.Run("keeps file within limit", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "debug.log")
		if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
			t.Fatal(err)
		}

		rotateLog(path, 10)

		if _, err := os.Stat(path); err != nil {
			t.Fatalf("log file should remain when under limit: %v", err)
		}
	})

	t.Run("removes file over limit", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "debug.log")
		if err := os.WriteFile(path, []byte("0123456789abcdef"), 0o600); err != nil {
			t.Fatal(err)
		}

		rotateLog(path, 10)

		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("log file should be removed when over limit, stat err = %v", err)
		}
	})

	t.Run("ignores missing file", func(t *testing.T) {
		t.Parallel()

		rotateLog(filepath.Join(t.TempDir(), "missing.log"), 10)
	})
}
