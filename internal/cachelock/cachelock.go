// Package cachelock provides atomic lock files to deduplicate concurrent cache refreshes.
package cachelock

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"time"
)

// Acquire atomically creates lockPath to deduplicate concurrent refreshes.
// Returns a release function and true on success. Fails closed (returns nil, false)
// if another process holds a lock newer than ttl or if the lock file cannot be created.
// If a holder is killed (e.g. SIGKILL) before calling release, the orphaned lock
// blocks new refreshes until ttl elapses, after which one contender reclaims it.
// Release only removes lockPath when it still holds this acquisition's token.
func Acquire(lockPath string, ttl time.Duration) (func(), bool) {
	token := newToken()
	if create(lockPath, token) {
		return releaseFunc(lockPath, token), true
	}
	info, err := os.Stat(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && create(lockPath, token) {
			return releaseFunc(lockPath, token), true
		}
		return nil, false
	}
	if time.Since(info.ModTime()) <= ttl {
		return nil, false
	}

	// Serialize stale-lock reclamation so concurrent contenders cannot delete a freshly recreated lock.
	reclaimPath := lockPath + ".reclaim"
	if !create(reclaimPath, token) {
		if rInfo, rErr := os.Stat(reclaimPath); rErr == nil && time.Since(rInfo.ModTime()) > ttl {
			_ = os.Remove(reclaimPath)
		}
		return nil, false
	}
	defer func() { _ = os.Remove(reclaimPath) }()

	// Re-check lockPath now that we own reclaimPath.
	info, err = os.Stat(lockPath)
	if err == nil && time.Since(info.ModTime()) <= ttl {
		return nil, false
	}
	_ = os.Remove(lockPath)
	if !create(lockPath, token) {
		return nil, false
	}
	return releaseFunc(lockPath, token), true
}

// releaseFunc returns a cleanup function that removes lockPath only if its
// contents still match token, avoiding deleting a lock reclaimed by another holder.
func releaseFunc(lockPath string, token []byte) func() {
	return func() {
		got, err := os.ReadFile(lockPath)
		if err != nil || !bytes.Equal(got, token) {
			return
		}
		_ = os.Remove(lockPath)
	}
}

// newToken generates a random ownership token for a single lock acquisition.
func newToken() []byte {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	dst := make([]byte, hex.EncodedLen(len(raw)))
	hex.Encode(dst, raw[:])
	return dst
}

// create attempts an atomic exclusive create of lockPath and writes token to it.
func create(lockPath string, token []byte) bool {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_, writeErr := f.Write(token)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(lockPath)
		return false
	}
	return true
}
