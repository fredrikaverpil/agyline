// Package paths provides cache and log file path construction for agyline.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// CacheDir returns the directory for agyline cache and log files.
func CacheDir() string {
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = os.TempDir()
	}
	return filepath.Join(base, "agyline")
}

// CacheFile returns the full path for a file inside the agyline cache directory.
func CacheFile(filename string) string {
	return filepath.Join(CacheDir(), filename)
}
