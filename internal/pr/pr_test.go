package pr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestEvaluatePR(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   ghPR
		want *Response
	}{
		{
			name: "open pending PR",
			in: ghPR{
				Number:         41,
				URL:            "https://github.com/owner/repo/pull/41",
				State:          "OPEN",
				ReviewDecision: "REVIEW_REQUIRED",
			},
			want: &Response{
				Number: 41,
				URL:    "https://github.com/owner/repo/pull/41",
				Status: StatusPending,
			},
		},
		{
			name: "open approved PR is ready",
			in: ghPR{
				Number:         12,
				URL:            "https://github.com/owner/repo/pull/12",
				State:          "OPEN",
				ReviewDecision: "APPROVED",
				StatusCheckRollup: []statusCheck{
					{Status: "COMPLETED", Conclusion: "SUCCESS"},
					{State: "SUCCESS"},
				},
			},
			want: &Response{
				Number: 12,
				URL:    "https://github.com/owner/repo/pull/12",
				Status: StatusReady,
			},
		},
		{
			name: "open PR without required review and passing checks is ready",
			in: ghPR{
				Number: 13,
				URL:    "https://github.com/owner/repo/pull/13",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{Status: "COMPLETED", Conclusion: "SUCCESS"},
				},
			},
			want: &Response{
				Number: 13,
				URL:    "https://github.com/owner/repo/pull/13",
				Status: StatusReady,
			},
		},
		{
			name: "open PR with in-progress check is pending",
			in: ghPR{
				Number:         14,
				URL:            "https://github.com/owner/repo/pull/14",
				State:          "OPEN",
				ReviewDecision: "APPROVED",
				StatusCheckRollup: []statusCheck{
					{Status: "IN_PROGRESS"},
				},
			},
			want: &Response{
				Number: 14,
				URL:    "https://github.com/owner/repo/pull/14",
				Status: StatusPending,
			},
		},
		{
			name: "open PR with changes requested is pending",
			in: ghPR{
				Number:         15,
				URL:            "https://github.com/owner/repo/pull/15",
				State:          "OPEN",
				ReviewDecision: "CHANGES_REQUESTED",
			},
			want: &Response{
				Number: 15,
				URL:    "https://github.com/owner/repo/pull/15",
				Status: StatusPending,
			},
		},
		{
			name: "open PR with failing check run overrides approved",
			in: ghPR{
				Number:         7,
				URL:            "https://github.com/owner/repo/pull/7",
				State:          "OPEN",
				ReviewDecision: "APPROVED",
				StatusCheckRollup: []statusCheck{
					{Conclusion: "SUCCESS"},
					{Conclusion: "FAILURE"},
				},
			},
			want: &Response{
				Number: 7,
				URL:    "https://github.com/owner/repo/pull/7",
				Status: StatusFailing,
			},
		},
		{
			name: "open PR with error status context",
			in: ghPR{
				Number: 8,
				URL:    "https://github.com/owner/repo/pull/8",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{State: "ERROR"},
				},
			},
			want: &Response{
				Number: 8,
				URL:    "https://github.com/owner/repo/pull/8",
				Status: StatusFailing,
			},
		},
		{
			name: "draft PR takes precedence over failing checks",
			in: ghPR{
				Number:  9,
				URL:     "https://github.com/owner/repo/pull/9",
				State:   "OPEN",
				IsDraft: true,
				StatusCheckRollup: []statusCheck{
					{Conclusion: "FAILURE"},
				},
			},
			want: &Response{
				Number: 9,
				URL:    "https://github.com/owner/repo/pull/9",
				Status: StatusDraft,
			},
		},
		{
			name: "merged PR returns StatusMerged",
			in: ghPR{
				Number: 41,
				URL:    "https://github.com/owner/repo/pull/41",
				State:  "MERGED",
			},
			want: &Response{
				Number: 41,
				URL:    "https://github.com/owner/repo/pull/41",
				Status: StatusMerged,
			},
		},
		{
			name: "closed PR returns StatusClosed",
			in: ghPR{
				Number: 41,
				URL:    "https://github.com/owner/repo/pull/41",
				State:  "CLOSED",
			},
			want: &Response{
				Number: 41,
				URL:    "https://github.com/owner/repo/pull/41",
				Status: StatusClosed,
			},
		},
		{
			name: "superseded failed check followed by passing rerun is ready",
			in: ghPR{
				Number: 16,
				URL:    "https://github.com/owner/repo/pull/16",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:00:00Z",
						Status:       "COMPLETED",
						Conclusion:   "FAILURE",
					},
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:05:00Z",
						Status:       "COMPLETED",
						Conclusion:   "SUCCESS",
					},
				},
			},
			want: &Response{
				Number: 16,
				URL:    "https://github.com/owner/repo/pull/16",
				Status: StatusReady,
			},
		},
		{
			name: "passing check superseded by newer failure (reverse order) is failing",
			in: ghPR{
				Number: 17,
				URL:    "https://github.com/owner/repo/pull/17",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:05:00Z",
						Status:       "COMPLETED",
						Conclusion:   "FAILURE",
					},
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:00:00Z",
						Status:       "COMPLETED",
						Conclusion:   "SUCCESS",
					},
				},
			},
			want: &Response{
				Number: 17,
				URL:    "https://github.com/owner/repo/pull/17",
				Status: StatusFailing,
			},
		},
		{
			name: "cancelled latest check is failing",
			in: ghPR{
				Number: 18,
				URL:    "https://github.com/owner/repo/pull/18",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{Name: "test", WorkflowName: "ci", Status: "COMPLETED", Conclusion: "CANCELLED"},
				},
			},
			want: &Response{
				Number: 18,
				URL:    "https://github.com/owner/repo/pull/18",
				Status: StatusFailing,
			},
		},
		{
			name: "stale check is pending",
			in: ghPR{
				Number: 19,
				URL:    "https://github.com/owner/repo/pull/19",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{Name: "test", WorkflowName: "ci", Status: "COMPLETED", Conclusion: "STALE"},
				},
			},
			want: &Response{
				Number: 19,
				URL:    "https://github.com/owner/repo/pull/19",
				Status: StatusPending,
			},
		},
		{
			name: "zero-time queued rerun after timestamped success is pending",
			in: ghPR{
				Number: 21,
				URL:    "https://github.com/owner/repo/pull/21",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:05:00Z",
						Status:       "COMPLETED",
						Conclusion:   "SUCCESS",
					},
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "0001-01-01T00:00:00Z",
						Status:       "QUEUED",
					},
				},
			},
			want: &Response{
				Number: 21,
				URL:    "https://github.com/owner/repo/pull/21",
				Status: StatusPending,
			},
		},
		{
			name: "zero-time queued rerun before timestamped success is pending",
			in: ghPR{
				Number: 22,
				URL:    "https://github.com/owner/repo/pull/22",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "0001-01-01T00:00:00Z",
						Status:       "QUEUED",
					},
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:05:00Z",
						Status:       "COMPLETED",
						Conclusion:   "SUCCESS",
					},
				},
			},
			want: &Response{
				Number: 22,
				URL:    "https://github.com/owner/repo/pull/22",
				Status: StatusPending,
			},
		},
		{
			name: "empty-time queued rerun after timestamped success is pending",
			in: ghPR{
				Number: 23,
				URL:    "https://github.com/owner/repo/pull/23",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:05:00Z",
						Status:       "COMPLETED",
						Conclusion:   "SUCCESS",
					},
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "",
						Status:       "QUEUED",
					},
				},
			},
			want: &Response{
				Number: 23,
				URL:    "https://github.com/owner/repo/pull/23",
				Status: StatusPending,
			},
		},
		{
			name: "empty-time queued rerun before timestamped success is pending",
			in: ghPR{
				Number: 24,
				URL:    "https://github.com/owner/repo/pull/24",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "",
						Status:       "QUEUED",
					},
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:05:00Z",
						Status:       "COMPLETED",
						Conclusion:   "SUCCESS",
					},
				},
			},
			want: &Response{
				Number: 24,
				URL:    "https://github.com/owner/repo/pull/24",
				Status: StatusPending,
			},
		},
		{
			name: "timestamped check is not overwritten by untimestamped completed check",
			in: ghPR{
				Number: 25,
				URL:    "https://github.com/owner/repo/pull/25",
				State:  "OPEN",
				StatusCheckRollup: []statusCheck{
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "2026-12-30T19:05:00Z",
						Status:       "COMPLETED",
						Conclusion:   "SUCCESS",
					},
					{
						Name:         "validate",
						WorkflowName: "pr",
						StartedAt:    "",
						Status:       "COMPLETED",
						Conclusion:   "FAILURE",
					},
				},
			},
			want: &Response{
				Number: 25,
				URL:    "https://github.com/owner/repo/pull/25",
				Status: StatusReady,
			},
		},
		{
			name: "unknown state returns nil",
			in: ghPR{
				Number: 20,
				State:  "UNKNOWN",
			},
			want: nil,
		},
		{
			name: "zero PR number returns nil",
			in: ghPR{
				Number: 0,
				State:  "OPEN",
			},
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := evaluatePR(tt.in)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("evaluatePR() = %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("evaluatePR() = nil, want %+v", tt.want)
			}
			if *got != *tt.want {
				t.Errorf("evaluatePR() = %+v, want %+v", *got, *tt.want)
			}
		})
	}
}

func TestCacheKey(t *testing.T) {
	t.Parallel()

	k1 := CacheKey("/repo/a", "main")
	k2 := CacheKey("/repo/a", "feat")
	k3 := CacheKey("/repo/b", "main")
	if k1 == k2 || k1 == k3 || k2 == k3 {
		t.Errorf("expected distinct cache keys, got %q, %q, %q", k1, k2, k3)
	}
	if k1 != CacheKey("/repo/a", "main") {
		t.Errorf("CacheKey is not deterministic")
	}
}

func TestFetchCaching(t *testing.T) {
	orig := fetchPRFunc
	t.Cleanup(func() { fetchPRFunc = orig })

	t.Run("fetches and caches open PR", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return &ghPR{
				Number:         41,
				URL:            "https://github.com/owner/repo/pull/41",
				State:          "OPEN",
				ReviewDecision: "APPROVED",
			}, nil
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		got1, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil {
			t.Fatalf("first Fetch() error = %v", err)
		}
		got2, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil {
			t.Fatalf("second Fetch() error = %v", err)
		}
		if calls != 1 {
			t.Errorf("fetch calls = %d, want 1", calls)
		}
		want := Response{Number: 41, URL: "https://github.com/owner/repo/pull/41", Status: StatusReady}
		if got1 == nil || *got1 != want || got2 == nil || *got2 != want {
			t.Errorf("Fetch() = %+v / %+v, want %+v", got1, got2, want)
		}
	})

	t.Run("caches no-PR result", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return nil, errNoPR
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		got1, err := Fetch(context.Background(), "/repo", "main", cachePath)
		if err != nil || got1 != nil {
			t.Fatalf("first Fetch() = (%+v, %v), want (nil, nil)", got1, err)
		}
		got2, err := Fetch(context.Background(), "/repo", "main", cachePath)
		if err != nil || got2 != nil {
			t.Fatalf("second Fetch() = (%+v, %v), want (nil, nil)", got2, err)
		}
		if calls != 1 {
			t.Errorf("fetch calls = %d, want 1", calls)
		}
	})

	t.Run("caches transient failure", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return nil, errors.New("network timeout")
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		_, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err == nil {
			t.Fatal("first Fetch() expected error, got nil")
		}
		got, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil || got != nil {
			t.Fatalf("second Fetch() = (%+v, %v), want (nil, nil)", got, err)
		}
		if calls != 1 {
			t.Errorf("fetch calls = %d, want 1", calls)
		}
	})

	t.Run("expired cache refetches", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return &ghPR{Number: 99, URL: "https://github.com/owner/repo/pull/99", State: "OPEN"}, nil
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		stale, err := json.Marshal(cacheEntry{
			Timestamp: time.Now().Add(-5 * time.Minute).Unix(),
			OK:        true,
			Data:      &Response{Number: 41, Status: StatusPending},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cachePath, stale, 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if calls != 1 || got == nil || got.Number != 99 {
			t.Errorf("Fetch() = (%+v, calls=%d), want PR #99 with 1 call", got, calls)
		}
	})

	t.Run("unavailable gh uses longer TTL", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return nil, errGHUnavailable
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		got, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil || got != nil {
			t.Fatalf("first Fetch() = (%+v, %v), want (nil, nil)", got, err)
		}

		// Backdate entry past ttlFail (30s) but within ttlUnavailable (15m).
		entry, err := json.Marshal(cacheEntry{
			Timestamp:   time.Now().Add(-5 * time.Minute).Unix(),
			OK:          false,
			Unavailable: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cachePath, entry, 0o600); err != nil {
			t.Fatal(err)
		}

		got, err = Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil || got != nil {
			t.Fatalf("second Fetch() = (%+v, %v), want (nil, nil)", got, err)
		}
		if calls != 1 {
			t.Errorf("fetch calls = %d, want 1", calls)
		}
	})

	t.Run("active lock returns stale PR without duplicate fetch", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return &ghPR{Number: 99, URL: "https://github.com/owner/repo/pull/99", State: "OPEN"}, nil
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		stale, err := json.Marshal(cacheEntry{
			Timestamp: time.Now().Add(-5 * time.Minute).Unix(),
			OK:        true,
			Data:      &Response{Number: 41, URL: "https://github.com/owner/repo/pull/41", Status: StatusPending},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cachePath, stale, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cachePath+".lock", nil, 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if calls != 0 {
			t.Errorf("fetch calls = %d, want 0 while lock is held", calls)
		}
		if got == nil || got.Number != 41 {
			t.Errorf("Fetch() = %+v, want stale PR #41", got)
		}
	})

	t.Run("stale lock is reclaimed and refetches", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return &ghPR{Number: 99, URL: "https://github.com/owner/repo/pull/99", State: "OPEN"}, nil
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		lockPath := cachePath + ".lock"
		if err := os.WriteFile(lockPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Minute)
		if err := os.Chtimes(lockPath, old, old); err != nil {
			t.Fatal(err)
		}

		got, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if calls != 1 || got == nil || got.Number != 99 {
			t.Errorf("Fetch() = (%+v, calls=%d), want PR #99 with 1 call", got, calls)
		}
	})

	t.Run("transient failure preserves stale PR during fail TTL", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return nil, errors.New("network timeout")
		}

		cachePath := filepath.Join(t.TempDir(), "pr.json")
		stale, err := json.Marshal(cacheEntry{
			Timestamp: time.Now().Add(-5 * time.Minute).Unix(),
			OK:        true,
			Data:      &Response{Number: 41, URL: "https://github.com/owner/repo/pull/41", Status: StatusReady},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cachePath, stale, 0o600); err != nil {
			t.Fatal(err)
		}

		got1, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err == nil {
			t.Fatal("first Fetch() expected error, got nil")
		}
		if got1 == nil || got1.Number != 41 {
			t.Fatalf("first Fetch() = %+v, want stale PR #41", got1)
		}

		got2, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil || got2 == nil || got2.Number != 41 {
			t.Fatalf("second Fetch() = (%+v, %v), want cached stale PR #41 with nil err", got2, err)
		}
		if calls != 1 {
			t.Errorf("fetch calls = %d, want 1", calls)
		}
	})

	t.Run("unwritable cache dir fails closed without fetching", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return &ghPR{Number: 41, State: "OPEN"}, nil
		}

		cachePath := filepath.Join(t.TempDir(), "missing-dir", "pr.json")
		got, err := Fetch(context.Background(), "/repo", "feat", cachePath)
		if err != nil || got != nil {
			t.Fatalf("Fetch() = (%+v, %v), want (nil, nil)", got, err)
		}
		if calls != 0 {
			t.Errorf("fetch calls = %d, want 0 when lock cannot be created", calls)
		}
	})

	t.Run("empty dir or branch skips lookup", func(t *testing.T) {
		calls := 0
		fetchPRFunc = func(context.Context, string) (*ghPR, error) {
			calls++
			return nil, errors.New("should not be called")
		}

		got, err := Fetch(context.Background(), "", "feat", filepath.Join(t.TempDir(), "pr.json"))
		if err != nil || got != nil {
			t.Fatalf("Fetch(empty dir) = (%+v, %v), want (nil, nil)", got, err)
		}
		got, err = Fetch(context.Background(), "/repo", "", filepath.Join(t.TempDir(), "pr.json"))
		if err != nil || got != nil {
			t.Fatalf("Fetch(empty branch) = (%+v, %v), want (nil, nil)", got, err)
		}
		if calls != 0 {
			t.Errorf("fetch calls = %d, want 0", calls)
		}
	})
}

func TestClassifyGHError(t *testing.T) {
	t.Parallel()

	baseErr := errors.New("exit status 1")

	tests := []struct {
		name     string
		ctxErr   error
		cmdErr   error
		stderr   string
		wantIs   error
		wantText string
	}{
		{
			name:   "context timeout takes precedence",
			ctxErr: context.DeadlineExceeded,
			cmdErr: baseErr,
			stderr: "",
			wantIs: context.DeadlineExceeded,
		},
		{
			name:   "no PR for branch",
			cmdErr: baseErr,
			stderr: `no pull requests found for branch "main"`,
			wantIs: errNoPR,
		},
		{
			name:   "gh auth login required",
			cmdErr: baseErr,
			stderr: "To get started with GitHub CLI, please run:  gh auth login",
			wantIs: errGHUnavailable,
		},
		{
			name:   "expired token 401",
			cmdErr: baseErr,
			stderr: "HTTP 401: Bad credentials",
			wantIs: errGHUnavailable,
		},
		{
			name:   "no git remotes",
			cmdErr: baseErr,
			stderr: "no git remotes found",
			wantIs: errGHUnavailable,
		},
		{
			name:     "generic stderr includes message and wraps cmdErr",
			cmdErr:   baseErr,
			stderr:   "HTTP 502: Bad Gateway\n",
			wantIs:   baseErr,
			wantText: "gh pr view: HTTP 502: Bad Gateway: exit status 1",
		},
		{
			name:     "empty stderr wraps cmdErr cleanly",
			cmdErr:   baseErr,
			stderr:   "",
			wantIs:   baseErr,
			wantText: "gh pr view: exit status 1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := classifyGHError(tt.ctxErr, tt.cmdErr, tt.stderr)
			if !errors.Is(got, tt.wantIs) {
				t.Errorf("classifyGHError() = %v, want errors.Is(_, %v)", got, tt.wantIs)
			}
			if tt.wantText != "" && got.Error() != tt.wantText {
				t.Errorf("classifyGHError().Error() = %q, want %q", got.Error(), tt.wantText)
			}
		})
	}
}

// TestFetchPRViaGH mutates process-wide PATH via t.Setenv and is intentionally sequential.
func TestFetchPRViaGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gh requires POSIX sh")
	}

	writeFakeGH := func(t *testing.T, script string) {
		t.Helper()
		binDir := t.TempDir()
		ghPath := filepath.Join(binDir, "gh")
		if err := os.WriteFile(ghPath, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}

	t.Run("decodes valid gh JSON output and passes expected args and dir", func(t *testing.T) {
		workDir := t.TempDir()
		recordFile := filepath.Join(t.TempDir(), "invoked.txt")
		payload := `{"number":41,"url":"https://github.com/o/r/pull/41","state":"OPEN",` +
			`"reviewDecision":"APPROVED","statusCheckRollup":[` +
			`{"name":"ci","workflowName":"pr","startedAt":"0001-01-01T00:00:00Z","status":"QUEUED"}]}`
		writeFakeGH(
			t,
			`printf '%s\n%s\n' "$PWD" "$*" > "`+recordFile+`"`+"\n"+`printf '`+payload+`'`,
		)

		got, err := fetchPRViaGH(t.Context(), workDir)
		if err != nil {
			t.Fatalf("fetchPRViaGH() error = %v", err)
		}
		want := &ghPR{
			Number:         41,
			URL:            "https://github.com/o/r/pull/41",
			State:          "OPEN",
			ReviewDecision: "APPROVED",
			StatusCheckRollup: []statusCheck{{
				Name:         "ci",
				WorkflowName: "pr",
				StartedAt:    "0001-01-01T00:00:00Z",
				Status:       "QUEUED",
			}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("fetchPRViaGH() = %+v, want %+v", got, want)
		}

		recorded, err := os.ReadFile(recordFile)
		if err != nil {
			t.Fatalf("read recorded invocation: %v", err)
		}
		wantInvoked := workDir + "\npr view --json number,url,state,isDraft,reviewDecision,statusCheckRollup\n"
		if string(recorded) != wantInvoked {
			t.Errorf("gh invocation = %q, want %q", string(recorded), wantInvoked)
		}
	})

	t.Run("returns errGHNotFound when gh is missing from PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())

		_, err := fetchPRViaGH(t.Context(), t.TempDir())
		if !errors.Is(err, errGHNotFound) {
			t.Errorf("fetchPRViaGH() error = %v, want %v", err, errGHNotFound)
		}
	})

	t.Run("maps no pull requests stderr to errNoPR", func(t *testing.T) {
		writeFakeGH(t, `printf 'no pull requests found for branch "main"\n' >&2; exit 1`)

		_, err := fetchPRViaGH(t.Context(), t.TempDir())
		if !errors.Is(err, errNoPR) {
			t.Errorf("fetchPRViaGH() error = %v, want %v", err, errNoPR)
		}
	})

	t.Run("maps auth required stderr to errGHUnavailable", func(t *testing.T) {
		writeFakeGH(t, `printf 'To get started with GitHub CLI, please run:  gh auth login\n' >&2; exit 1`)

		_, err := fetchPRViaGH(t.Context(), t.TempDir())
		if !errors.Is(err, errGHUnavailable) {
			t.Errorf("fetchPRViaGH() error = %v, want %v", err, errGHUnavailable)
		}
	})

	t.Run("returns error on invalid JSON", func(t *testing.T) {
		writeFakeGH(t, `printf 'not json'`)

		_, err := fetchPRViaGH(t.Context(), t.TempDir())
		if err == nil {
			t.Fatal("fetchPRViaGH() error = nil, want decode error")
		}
	})
}
