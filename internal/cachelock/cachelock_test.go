package cachelock

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAcquire(t *testing.T) {
	t.Parallel()

	t.Run("acquires and releases lock", func(t *testing.T) {
		t.Parallel()

		lockPath := filepath.Join(t.TempDir(), "cache.json.lock")
		release, ok := Acquire(lockPath, time.Minute)
		if !ok || release == nil {
			t.Fatal("Acquire() = false, want true")
		}
		if _, err := os.Stat(lockPath); err != nil {
			t.Fatalf("lock file missing after Acquire: %v", err)
		}

		// Second caller sees active lock and fails closed.
		release2, ok2 := Acquire(lockPath, time.Minute)
		if ok2 || release2 != nil {
			t.Fatal("second Acquire() = true while held, want false")
		}

		release()
		if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
			t.Fatalf("lock file still exists after release: %v", err)
		}

		// Subsequent acquire succeeds after release.
		release3, ok3 := Acquire(lockPath, time.Minute)
		if !ok3 || release3 == nil {
			t.Fatal("Acquire() after release = false, want true")
		}
		release3()
	})

	t.Run("reclaims stale lock older than ttl", func(t *testing.T) {
		t.Parallel()

		lockPath := filepath.Join(t.TempDir(), "cache.json.lock")
		if err := os.WriteFile(lockPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Minute)
		if err := os.Chtimes(lockPath, old, old); err != nil {
			t.Fatal(err)
		}

		release, ok := Acquire(lockPath, 5*time.Second)
		if !ok || release == nil {
			t.Fatal("Acquire() on stale lock = false, want true")
		}
		release()
	})

	t.Run("release does not remove a reclaimed lock owned by another holder", func(t *testing.T) {
		t.Parallel()

		lockPath := filepath.Join(t.TempDir(), "cache.json.lock")
		release1, ok := Acquire(lockPath, 5*time.Second)
		if !ok {
			t.Fatal("first Acquire() = false, want true")
		}

		// Age lock1 so a second holder reclaims it.
		old := time.Now().Add(-time.Minute)
		if err := os.Chtimes(lockPath, old, old); err != nil {
			t.Fatal(err)
		}

		release2, ok := Acquire(lockPath, 5*time.Second)
		if !ok {
			t.Fatal("second Acquire() after staleness = false, want true")
		}
		defer release2()

		// Releasing lock1 must not remove lock2's file.
		release1()
		if _, err := os.Stat(lockPath); err != nil {
			t.Fatalf("lock2 file removed by lock1 release: %v", err)
		}

		// A third caller must still see lock2 as held.
		if release3, ok3 := Acquire(lockPath, time.Minute); ok3 {
			release3()
			t.Fatal("third Acquire() succeeded while lock2 was still held")
		}
	})

	t.Run("fails closed when parent directory does not exist", func(t *testing.T) {
		t.Parallel()

		lockPath := filepath.Join(t.TempDir(), "missing", "cache.json.lock")
		release, ok := Acquire(lockPath, time.Minute)
		if ok || release != nil {
			t.Fatal("Acquire() in missing dir = true, want false")
		}
	})

	t.Run("allows only one concurrent winner", func(t *testing.T) {
		t.Parallel()

		lockPath := filepath.Join(t.TempDir(), "cache.json.lock")
		const callers = 16
		var winners atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range callers {
			wg.Go(func() {
				<-start
				if release, ok := Acquire(lockPath, time.Minute); ok {
					winners.Add(1)
					// Hold lock until all goroutines finish contending.
					t.Cleanup(release)
				}
			})
		}

		close(start)
		wg.Wait()

		if got := winners.Load(); got != 1 {
			t.Errorf("concurrent winners = %d, want 1", got)
		}
	})

	t.Run("allows only one concurrent winner when reclaiming a stale lock", func(t *testing.T) {
		t.Parallel()

		lockPath := filepath.Join(t.TempDir(), "cache.json.lock")
		if err := os.WriteFile(lockPath, []byte("stale-token"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Minute)
		if err := os.Chtimes(lockPath, old, old); err != nil {
			t.Fatal(err)
		}

		const callers = 16
		var winners atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range callers {
			wg.Go(func() {
				<-start
				if release, ok := Acquire(lockPath, 5*time.Second); ok {
					winners.Add(1)
					t.Cleanup(release)
				}
			})
		}

		close(start)
		wg.Wait()

		if got := winners.Load(); got != 1 {
			t.Errorf("concurrent stale-reclaim winners = %d, want 1", got)
		}
	})
}
