// Package pr looks up the GitHub pull request for the current git branch
// via the gh CLI with file-based caching.
package pr

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fredrikaverpil/agyline/internal/jsonfile"
)

// Status represents the display state of a pull request.
type Status string

const (
	// StatusReady indicates an open PR whose checks have passed and no reviews are blocking it.
	StatusReady Status = "ready"
	// StatusPending indicates an open PR waiting on checks, review, or changes requested.
	StatusPending Status = "pending"
	// StatusFailing indicates an open PR with one or more failing status checks.
	StatusFailing Status = "failing"
	// StatusDraft indicates an open draft PR.
	StatusDraft Status = "draft"
	// StatusMerged indicates a merged PR.
	StatusMerged Status = "merged"
	// StatusClosed indicates a closed (unmerged) PR.
	StatusClosed Status = "closed"
)

// Response holds the normalized pull request metadata for rendering.
type Response struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Status Status `json:"status"`
}

// ghPR is the subset of `gh pr view --json` fields used at runtime.
type ghPR struct {
	Number            int           `json:"number"`
	URL               string        `json:"url"`
	State             string        `json:"state"`
	IsDraft           bool          `json:"isDraft"`
	ReviewDecision    string        `json:"reviewDecision"`
	StatusCheckRollup []statusCheck `json:"statusCheckRollup"`
}

type statusCheck struct {
	Name         string `json:"name"`
	WorkflowName string `json:"workflowName"`
	Context      string `json:"context"`
	StartedAt    string `json:"startedAt"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	State        string `json:"state"`
}

// cacheEntry is the on-disk cache format for PR lookup results.
type cacheEntry struct {
	Timestamp   int64     `json:"timestamp"`
	OK          bool      `json:"ok"`
	Unavailable bool      `json:"unavailable,omitempty"`
	Data        *Response `json:"data,omitempty"`
}

const (
	ioTimeout = 5 * time.Second
	waitDelay = 500 * time.Millisecond
	lockTTL   = ioTimeout + 2*time.Second

	ttlOK          = 1 * time.Minute
	ttlNotFound    = 30 * time.Second
	ttlFail        = 30 * time.Second
	ttlUnavailable = 15 * time.Minute
)

var (
	errCacheExpired  = errors.New("cache expired")
	errCachedFailure = errors.New("cached PR lookup failure")
	errNoPR          = errors.New("no pull request for branch")
	errGHNotFound    = errors.New("gh CLI not found")
	errGHUnavailable = errors.New("gh CLI unavailable for repo")

	fetchPRFunc = fetchPRViaGH
)

// CacheKey returns a stable cache filename scoped to dir and branch.
func CacheKey(dir, branch string) string {
	sum := sha256.Sum256([]byte(dir + "\x00" + branch))
	return fmt.Sprintf("pr-%x.json", sum[:6])
}

// Fetch returns the pull request for dir/branch with file-based caching.
// Returns (nil, nil) when no PR exists or when gh is unavailable. On transient
// failures or active lock contention, preserves and returns any stale cached PR.
func Fetch(ctx context.Context, dir, branch, cachePath string) (*Response, error) {
	if dir == "" || branch == "" {
		return nil, nil
	}

	cached, stale, err := readCache(cachePath)
	if err == nil || errors.Is(err, errCachedFailure) {
		return cached, nil
	}

	lockPath := cachePath + ".lock"
	if !acquireLock(lockPath) {
		return stale, nil
	}
	defer func() { _ = os.Remove(lockPath) }()

	// Re-check cache in case another process populated it just before we acquired the lock.
	if cached, stale, err = readCache(cachePath); err == nil || errors.Is(err, errCachedFailure) {
		return cached, nil
	}

	log.Printf("pr: fetching (%s)", branch)
	raw, fetchErr := fetchPRFunc(ctx, dir)
	if fetchErr != nil {
		if errors.Is(fetchErr, errNoPR) {
			writeCache(cachePath, nil, true, false)
			return nil, nil
		}
		if errors.Is(fetchErr, errGHNotFound) || errors.Is(fetchErr, errGHUnavailable) {
			log.Printf("pr: skipping (%v)", fetchErr)
			writeCache(cachePath, nil, false, true)
			return nil, nil
		}
		writeCache(cachePath, stale, false, false)
		return stale, fmt.Errorf("fetch PR: %w", fetchErr)
	}

	resp := evaluatePR(*raw)
	writeCache(cachePath, resp, true, false)
	return resp, nil
}

// FetchAsync looks up the PR in a goroutine. Results are written to *out.
func FetchAsync(ctx context.Context, dir, branch, cachePath string, wg *sync.WaitGroup, out **Response) {
	if dir == "" || branch == "" {
		return
	}
	wg.Go(func() {
		resp, err := Fetch(ctx, dir, branch, cachePath)
		if err != nil {
			log.Printf("pr: %v", err)
		}
		*out = resp
	})
}

// evaluatePR converts a raw gh PR payload into a normalized Response, returning
// nil when the PR lacks a valid number or has an unrecognized state.
func evaluatePR(p ghPR) *Response {
	if p.Number <= 0 {
		return nil
	}

	var st Status
	switch strings.ToUpper(strings.TrimSpace(p.State)) {
	case "MERGED":
		st = StatusMerged
	case "CLOSED":
		st = StatusClosed
	case "OPEN":
		st = evaluateOpenPR(p)
	default:
		return nil
	}

	return &Response{
		Number: p.Number,
		URL:    strings.TrimSpace(p.URL),
		Status: st,
	}
}

// evaluateOpenPR determines the display status of an open pull request.
func evaluateOpenPR(p ghPR) Status {
	checks := latestChecks(p.StatusCheckRollup)
	switch {
	case p.IsDraft:
		return StatusDraft
	case hasFailingCheck(checks):
		return StatusFailing
	case hasPendingCheck(checks):
		return StatusPending
	}

	switch strings.ToUpper(strings.TrimSpace(p.ReviewDecision)) {
	case "REVIEW_REQUIRED", "CHANGES_REQUESTED":
		return StatusPending
	default:
		return StatusReady
	}
}

// latestChecks deduplicates statusCheckRollup entries, keeping only the latest
// run per (workflowName, name) for CheckRuns and per context for StatusContexts.
func latestChecks(checks []statusCheck) []statusCheck {
	if len(checks) <= 1 {
		return checks
	}

	idxByKey := make(map[string]int, len(checks))
	out := make([]statusCheck, 0, len(checks))

	for _, c := range checks {
		key := checkKey(c)
		if key == "" {
			out = append(out, c)
			continue
		}
		if idx, exists := idxByKey[key]; exists {
			if isNewerCheck(c, out[idx]) {
				out[idx] = c
			}
			continue
		}
		idxByKey[key] = len(out)
		out = append(out, c)
	}
	return out
}

// checkKey returns the deduplication key for a check run or status context,
// or "" when neither name nor context is populated.
func checkKey(c statusCheck) string {
	if name := strings.TrimSpace(c.Name); name != "" {
		return strings.TrimSpace(c.WorkflowName) + "\x00" + name
	}
	if ctx := strings.TrimSpace(c.Context); ctx != "" {
		return "\x01" + ctx
	}
	return ""
}

// parseStartedAt parses an RFC3339 StartedAt timestamp, treating empty,
// unparseable, and zero-value timestamps (e.g. 0001-01-01T00:00:00Z from gh)
// as missing.
func parseStartedAt(raw string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil || t.IsZero() {
		return time.Time{}, false
	}
	return t, true
}

// isNewerCheck reports whether candidate should replace existing.
// Compares valid StartedAt timestamps when both are present. When only one
// check lacks a timestamp, prefers an unfinished (pending) untimestamped check
// (e.g. a queued rerun) over a timestamped check; otherwise prefers the
// timestamped check. When neither has a timestamp, prefers candidate.
func isNewerCheck(candidate, existing statusCheck) bool {
	t1, ok1 := parseStartedAt(candidate.StartedAt)
	t2, ok2 := parseStartedAt(existing.StartedAt)
	switch {
	case ok1 && ok2:
		return !t1.Before(t2)
	case !ok1 && ok2:
		return isPendingCheck(candidate)
	case ok1 && !ok2:
		return !isPendingCheck(existing)
	default:
		return isPendingCheck(candidate) || !isPendingCheck(existing)
	}
}

// hasFailingCheck reports whether any check run or status context has failed or been cancelled.
func hasFailingCheck(checks []statusCheck) bool {
	for _, c := range checks {
		switch strings.ToUpper(strings.TrimSpace(c.Conclusion)) {
		case "FAILURE", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "CANCELLED":
			return true
		}
		switch strings.ToUpper(strings.TrimSpace(c.State)) {
		case "FAILURE", "ERROR":
			return true
		}
	}
	return false
}

// hasPendingCheck reports whether any check run or status context is still running, queued, or stale.
func hasPendingCheck(checks []statusCheck) bool {
	return slices.ContainsFunc(checks, isPendingCheck)
}

// isPendingCheck reports whether a single check run or status context is still running, queued, or stale.
func isPendingCheck(c statusCheck) bool {
	switch strings.ToUpper(strings.TrimSpace(c.Status)) {
	case "QUEUED", "IN_PROGRESS", "WAITING", "PENDING", "REQUESTED":
		return true
	}
	if strings.EqualFold(strings.TrimSpace(c.Conclusion), "STALE") {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(c.State)) {
	case "PENDING", "EXPECTED":
		return true
	}
	return false
}

// readCache reads and validates cached PR lookup data.
// When an entry has expired, its previous Data is returned as stale so a caller
// that loses the refresh lock or hits a transient error can still render it.
func readCache(cachePath string) (cached, stale *Response, err error) {
	entry, err := jsonfile.Read[cacheEntry](cachePath)
	if err != nil {
		return nil, nil, err
	}

	age := time.Since(time.Unix(entry.Timestamp, 0))
	if entry.OK {
		if entry.Data != nil && age < ttlOK {
			return entry.Data, nil, nil
		}
		if entry.Data == nil && age < ttlNotFound {
			return nil, nil, nil
		}
		return nil, entry.Data, errCacheExpired
	}
	if entry.Unavailable && age < ttlUnavailable {
		return nil, nil, errCachedFailure
	}
	if !entry.Unavailable && age < ttlFail {
		return entry.Data, nil, errCachedFailure
	}
	return nil, entry.Data, errCacheExpired
}

// writeCache writes PR lookup data to the cache file.
func writeCache(cachePath string, resp *Response, ok, unavailable bool) {
	jsonfile.Write(cachePath, cacheEntry{
		Timestamp:   time.Now().Unix(),
		OK:          ok,
		Unavailable: unavailable,
		Data:        resp,
	})
}

// acquireLock atomically creates lockPath to deduplicate concurrent refreshes.
// Fails closed (returns false) if another process holds a fresh lock or if the
// lock file cannot be created. Stale locks older than lockTTL are reclaimed once.
func acquireLock(lockPath string) bool {
	if createLock(lockPath) {
		return true
	}
	info, err := os.Stat(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return createLock(lockPath)
		}
		return false
	}
	if time.Since(info.ModTime()) <= lockTTL {
		return false
	}
	_ = os.Remove(lockPath)
	return createLock(lockPath)
}

// createLock attempts an atomic exclusive create of lockPath.
func createLock(lockPath string) bool {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// fetchPRViaGH invokes `gh pr view` for the current branch in dir.
func fetchPRViaGH(ctx context.Context, dir string) (*ghPR, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, errGHNotFound
	}

	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		"gh",
		"pr",
		"view",
		"--json",
		"number,url,state,isDraft,reviewDecision,statusCheckRollup",
	)
	cmd.Dir = dir
	cmd.WaitDelay = waitDelay

	out, err := cmd.Output()
	if err != nil {
		var stderr string
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr = string(exitErr.Stderr)
		}
		return nil, classifyGHError(ctx.Err(), err, stderr)
	}

	var p ghPR
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, fmt.Errorf("decode gh pr view output: %w", err)
	}
	return &p, nil
}

// classifyGHError maps a `gh pr view` failure to sentinel or descriptive errors.
func classifyGHError(ctxErr, cmdErr error, stderr string) error {
	if ctxErr != nil {
		return fmt.Errorf("gh pr view: %w", ctxErr)
	}

	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "no pull requests found") {
		return errNoPR
	}
	for _, needle := range []string{
		"gh auth login",
		"not logged into",
		"http 401",
		"bad credentials",
		"no git remotes found",
	} {
		if strings.Contains(lower, needle) {
			return errGHUnavailable
		}
	}

	if msg := strings.TrimSpace(stderr); msg != "" {
		return fmt.Errorf("gh pr view: %s: %w", msg, cmdErr)
	}
	return fmt.Errorf("gh pr view: %w", cmdErr)
}
