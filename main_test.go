package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/fredrikaverpil/agyline/internal/stdin"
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

func TestResolveBranch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		cfg        config
		data       stdin.Data
		gitBranch  string
		want       string
		wantLookup bool
	}{
		{
			name:       "skipped when flags disabled",
			cfg:        config{},
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "git"}},
			gitBranch:  "main",
			want:       "",
			wantLookup: false,
		},
		{
			name:       "skipped outside repository",
			cfg:        config{showGitBranch: true},
			data:       stdin.Data{Cwd: "/tmp"},
			gitBranch:  "main",
			want:       "",
			wantLookup: false,
		},
		{
			name:       "skipped for non-git VCS",
			cfg:        config{showGitBranch: true, showPR: true},
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "jj"}},
			gitBranch:  "main",
			want:       "",
			wantLookup: false,
		},
		{
			name:       "skipped when cwd is empty",
			cfg:        config{showGitBranch: true},
			data:       stdin.Data{VCS: &stdin.VCS{Type: "git"}},
			gitBranch:  "main",
			want:       "",
			wantLookup: false,
		},
		{
			name:       "calls git for git repo with showGitBranch",
			cfg:        config{showGitBranch: true},
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "git"}},
			gitBranch:  "feat/foo",
			want:       "feat/foo",
			wantLookup: true,
		},
		{
			name:       "calls git for git repo with showPR",
			cfg:        config{showPR: true},
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "git"}},
			gitBranch:  "feat/bar",
			want:       "feat/bar",
			wantLookup: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			called := false
			got := resolveBranch(t.Context(), tt.cfg, tt.data, func(_ context.Context, _ string) string {
				called = true
				return tt.gitBranch
			})
			if got != tt.want {
				t.Errorf("resolveBranch() = %q, want %q", got, tt.want)
			}
			if called != tt.wantLookup {
				t.Errorf("lookup called = %v, want %v", called, tt.wantLookup)
			}
		})
	}
}
