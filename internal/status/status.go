// Package status provides a plan-aware Google Service Health client with file-based caching.
package status

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fredrikaverpil/agyline/internal/cachelock"
	"github.com/fredrikaverpil/agyline/internal/jsonfile"
)

// Feed identifies which Google Service Health feed applies to a plan tier.
type Feed string

const (
	// FeedNone disables service status checks (consumer and unknown plans).
	FeedNone Feed = ""
	// FeedCloud queries the Google Cloud Service Health feed (Enterprise and Cloud plans).
	FeedCloud Feed = "cloud"
	// FeedWorkspace queries the Google Workspace Status Dashboard feed (Team and Workspace plans).
	FeedWorkspace Feed = "workspace"
)

// cacheEntry is the on-disk cache format for status data.
type cacheEntry struct {
	Timestamp int64     `json:"timestamp"`
	OK        bool      `json:"ok"`
	Feed      Feed      `json:"feed,omitempty"`
	Data      *Response `json:"data,omitempty"`
}

var (
	cloudIncidentsURL     = "https://status.cloud.google.com/incidents.json"
	workspaceIncidentsURL = "https://www.google.com/appsstatus/dashboard/incidents.json"
)

const (
	cloudDashboardURL     = "https://status.cloud.google.com"
	workspaceDashboardURL = "https://www.google.com/appsstatus/dashboard/"

	ioTimeout = 5 * time.Second
	lockTTL   = ioTimeout + 2*time.Second

	ttlOK       = 2 * time.Minute
	ttlFail     = 30 * time.Second
	maxStaleAge = 15 * time.Minute
)

var (
	cloudProductIDs = map[string]bool{
		"hZpxrZf6wIdajCN6y30V": true, // Google Antigravity for enterprises.
		"Z0FZJAMvEB4j3NbCJs6B": true, // Vertex Gemini API.
		"cxUh24jPxEXgyRlaVhuk": true, // Gemini Enterprise.
	}
	workspaceProductIDs = map[string]bool{
		"npdyhgECDJ6tB66MxXyo": true, // Gemini.
	}
)

var (
	errCacheExpired  = errors.New("cache expired")
	errCachedFailure = errors.New("cached status failure")
)

// Response is the normalized service status derived from Google Service Health incidents.
type Response struct {
	Indicator   string `json:"indicator"`
	Description string `json:"description"`
	URL         string `json:"url"`
}

// incident is the subset of a Google Service Health incident used at runtime.
// See incidentSchema in status_test.go for the full schema.
type incident struct {
	End              string            `json:"end"`
	ExternalDesc     string            `json:"external_desc"`
	Severity         string            `json:"severity"`
	StatusImpact     string            `json:"status_impact"`
	ServiceKey       string            `json:"service_key"`
	ServiceName      string            `json:"service_name"`
	AffectedProducts []affectedProduct `json:"affected_products"`
}

type affectedProduct struct {
	ID string `json:"id"`
}

// FeedForPlan maps an agy plan_tier string to its Google Service Health feed.
// Consumer plans (Free, Google AI Plus/Pro/Ultra) return FeedNone because no
// public consumer Antigravity/Gemini JSON status feed is exposed.
func FeedForPlan(planTier string) Feed {
	lower := strings.ToLower(strings.TrimSpace(planTier))
	switch {
	case strings.Contains(lower, "enterprise"),
		strings.Contains(lower, "cloud"),
		strings.Contains(lower, "vertex"):
		return FeedCloud
	case strings.Contains(lower, "workspace"),
		strings.Contains(lower, "team"),
		strings.Contains(lower, "business"):
		return FeedWorkspace
	default:
		return FeedNone
	}
}

// ReadResponse reads a Google Service Health incidents JSON file and evaluates
// it against all tracked Cloud and Workspace product IDs.
func ReadResponse(path string) (*Response, error) {
	incidents, err := jsonfile.Read[[]incident](path)
	if err != nil {
		return nil, err
	}
	return evaluateIncidents(*incidents, FeedNone), nil
}

// Fetch fetches service status for planTier with caching.
// Returns (nil, nil) for consumer/unknown plans, when the service is operational,
// or when a recent failure is cached. Returns stale cached status while another
// process holds the refresh lock, and clears status on transient fetch failures.
func Fetch(ctx context.Context, planTier, cachePath string) (*Response, error) {
	feed := FeedForPlan(planTier)
	if feed == FeedNone {
		return nil, nil
	}

	cached, stale, err := readCache(cachePath, feed)
	if err == nil {
		return activeResponse(cached), nil
	}
	if errors.Is(err, errCachedFailure) {
		return nil, nil
	}

	release, ok := cachelock.Acquire(cachePath+".lock", lockTTL)
	if !ok {
		return activeResponse(stale), nil
	}
	defer release()

	// Re-check cache in case another process populated it just before we acquired the lock.
	cached, _, err = readCache(cachePath, feed)
	if err == nil {
		return activeResponse(cached), nil
	}
	if errors.Is(err, errCachedFailure) {
		return nil, nil
	}

	log.Printf("status: fetching (%s)", feed)
	incidents, fetchErr := fetchIncidentsAPI(ctx, feed)
	if fetchErr != nil {
		writeCache(cachePath, feed, nil, false)
		return nil, fmt.Errorf("fetch status API: %w", fetchErr)
	}

	resp := evaluateIncidents(incidents, feed)
	writeCache(cachePath, feed, resp, true)
	return activeResponse(resp), nil
}

// activeResponse returns resp when it represents an active incident, or nil when operational.
func activeResponse(resp *Response) *Response {
	if resp == nil || resp.Indicator == "none" {
		return nil
	}
	return resp
}

// FetchAsync fetches service status in a goroutine when applicable to planTier.
// Results are written to *out.
func FetchAsync(ctx context.Context, planTier, cachePath string, wg *sync.WaitGroup, out **Response) {
	if FeedForPlan(planTier) == FeedNone {
		return
	}
	wg.Go(func() {
		resp, err := Fetch(ctx, planTier, cachePath)
		if err != nil {
			log.Printf("status: %v", err)
		}
		*out = resp
	})
}

// evaluateIncidents finds the highest-severity active incident matching the
// tracked product IDs for feed. When feed is FeedNone, both Cloud and Workspace
// product IDs are checked.
func evaluateIncidents(incidents []incident, feed Feed) *Response {
	worst := &Response{
		Indicator: "none",
		URL:       dashboardURL(feed),
	}
	worstRank := 0

	for _, inc := range incidents {
		if strings.TrimSpace(inc.End) != "" {
			continue
		}
		url, matched := matchFeed(inc, feed)
		if !matched {
			continue
		}
		indicator := mapIndicator(inc.Severity, inc.StatusImpact)
		rank := indicatorRank(indicator)
		if rank > worstRank {
			worstRank = rank
			desc := strings.TrimSpace(inc.ExternalDesc)
			if desc == "" {
				desc = strings.TrimSpace(inc.ServiceName)
			}
			worst = &Response{
				Indicator:   indicator,
				Description: desc,
				URL:         url,
			}
		}
	}

	return worst
}

// matchFeed reports whether inc affects any tracked product for feed and
// returns the corresponding status dashboard URL.
func matchFeed(inc incident, feed Feed) (string, bool) {
	switch feed {
	case FeedCloud:
		if matchesProducts(inc, cloudProductIDs) {
			return cloudDashboardURL, true
		}
		return "", false
	case FeedWorkspace:
		if matchesProducts(inc, workspaceProductIDs) {
			return workspaceDashboardURL, true
		}
		return "", false
	case FeedNone:
		if matchesProducts(inc, cloudProductIDs) {
			return cloudDashboardURL, true
		}
		if matchesProducts(inc, workspaceProductIDs) {
			return workspaceDashboardURL, true
		}
		return "", false
	default:
		return "", false
	}
}

// matchesProducts reports whether inc references any product ID in ids.
func matchesProducts(inc incident, ids map[string]bool) bool {
	if ids[inc.ServiceKey] {
		return true
	}
	for _, p := range inc.AffectedProducts {
		if ids[p.ID] {
			return true
		}
	}
	return false
}

// mapIndicator maps Google Service Health severity and status_impact to
// "minor", "major", or "critical".
func mapIndicator(severity, statusImpact string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "high":
		return "critical"
	case "medium":
		return "major"
	case "low":
		return "minor"
	}

	switch strings.ToUpper(strings.TrimSpace(statusImpact)) {
	case "SERVICE_OUTAGE":
		return "critical"
	case "SERVICE_DISRUPTION":
		return "major"
	case "SERVICE_INFORMATION":
		return "minor"
	default:
		return "minor"
	}
}

// indicatorRank orders indicators from least to most severe.
func indicatorRank(indicator string) int {
	switch indicator {
	case "minor":
		return 1
	case "major":
		return 2
	case "critical":
		return 3
	default:
		return 0
	}
}

// dashboardURL returns the human-facing status dashboard URL for feed.
func dashboardURL(feed Feed) string {
	switch feed {
	case FeedCloud:
		return cloudDashboardURL
	case FeedWorkspace:
		return workspaceDashboardURL
	default:
		return ""
	}
}

// incidentsURL returns the incidents.json endpoint URL for feed.
func incidentsURL(feed Feed) (string, error) {
	switch feed {
	case FeedCloud:
		return cloudIncidentsURL, nil
	case FeedWorkspace:
		return workspaceIncidentsURL, nil
	default:
		return "", fmt.Errorf("unsupported feed %q", feed)
	}
}

// readCache reads and validates cached status data for feed.
// When an entry for feed has expired, its previous Data is returned as stale
// so a caller that loses the refresh lock can still render it.
func readCache(cachePath string, feed Feed) (cached, stale *Response, err error) {
	entry, err := jsonfile.Read[cacheEntry](cachePath)
	if err != nil {
		return nil, nil, err
	}
	if entry.Feed != feed {
		return nil, nil, errors.New("cache feed mismatch")
	}

	age := time.Since(time.Unix(entry.Timestamp, 0))
	if entry.OK && age < ttlOK {
		if entry.Data == nil {
			return nil, nil, errors.New("cache hit but no data")
		}
		return entry.Data, nil, nil
	}
	if !entry.OK && age < ttlFail {
		return nil, nil, errCachedFailure
	}
	if age < maxStaleAge {
		return nil, entry.Data, errCacheExpired
	}
	return nil, nil, errCacheExpired
}

// writeCache writes status data to the cache file.
func writeCache(cachePath string, feed Feed, resp *Response, ok bool) {
	jsonfile.Write(cachePath, cacheEntry{
		Timestamp: time.Now().Unix(),
		OK:        ok,
		Feed:      feed,
		Data:      resp,
	})
}

// fetchIncidentsAPI fetches the Google Service Health incidents feed.
func fetchIncidentsAPI(ctx context.Context, feed Feed) ([]incident, error) {
	url, err := incidentsURL(feed)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		log.Printf("status: unexpected status %d", resp.StatusCode)
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}

	var incidents []incident
	if err := json.Unmarshal(body, &incidents); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return incidents, nil
}
