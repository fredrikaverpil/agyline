package paths

import (
	"path/filepath"
	"testing"
)

func TestCacheFile(t *testing.T) {
	t.Parallel()

	cacheDir := CacheDir()

	tests := []struct {
		name     string
		filename string
		want     string
	}{
		{
			name:     "debug log",
			filename: "debug.log",
			want:     filepath.Join(cacheDir, "debug.log"),
		},
		{
			name:     "status cache",
			filename: "status-cloud.json",
			want:     filepath.Join(cacheDir, "status-cloud.json"),
		},
		{
			name:     "update cache",
			filename: "update.json",
			want:     filepath.Join(cacheDir, "update.json"),
		},
		{
			name:     "stdin snapshot",
			filename: "stdin.json",
			want:     filepath.Join(cacheDir, "stdin.json"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := CacheFile(tt.filename)
			if got != tt.want {
				t.Errorf("CacheFile(%q) = %q, want %q", tt.filename, got, tt.want)
			}
		})
	}
}
