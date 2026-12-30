package main

import (
	"context"
	"testing"

	"github.com/fredrikaverpil/agyline/internal/stdin"
)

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
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "git", Branch: "main"}},
			want:       "",
			wantLookup: false,
		},
		{
			name:       "prefers stdin vcs.branch without calling git",
			cfg:        config{showGitBranch: true},
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "git", Branch: "feat/stdin"}},
			gitBranch:  "feat/git",
			want:       "feat/stdin",
			wantLookup: false,
		},
		{
			name:       "falls back to git lookup when stdin branch is empty",
			cfg:        config{showGitBranch: true},
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "git"}},
			gitBranch:  "feat/git",
			want:       "feat/git",
			wantLookup: true,
		},
		{
			name:       "uses stdin branch when cwd is empty and showGitBranch is enabled",
			cfg:        config{showGitBranch: true},
			data:       stdin.Data{VCS: &stdin.VCS{Type: "git", Branch: "feat/stdin"}},
			gitBranch:  "feat/git",
			want:       "feat/stdin",
			wantLookup: false,
		},
		{
			name:       "skips git lookup when cwd is empty",
			cfg:        config{showGitBranch: true},
			data:       stdin.Data{VCS: &stdin.VCS{Type: "git"}},
			gitBranch:  "feat/git",
			want:       "",
			wantLookup: false,
		},
		{
			name:       "prefers stdin branch for showPR when cwd is set",
			cfg:        config{showPR: true},
			data:       stdin.Data{Cwd: "/repo", VCS: &stdin.VCS{Type: "git", Branch: "feat/stdin"}},
			gitBranch:  "feat/pr",
			want:       "feat/stdin",
			wantLookup: false,
		},
		{
			name:       "resolves branch for showPR when cwd is set",
			cfg:        config{showPR: true},
			data:       stdin.Data{Cwd: "/repo"},
			gitBranch:  "feat/pr",
			want:       "feat/pr",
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
