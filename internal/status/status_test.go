package status

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fredrikaverpil/agyline/internal/jsonfile"
)

// incidentSchema is the complete JSON schema of an item in Google Service
// Health incidents.json (shared by Cloud and Workspace feeds).
// Used in tests with DisallowUnknownFields to detect when the API adds new fields.
// Update this struct and testdata/status*.json when the schema changes.
type incidentSchema struct {
	ID                          string                 `json:"id"`
	Number                      string                 `json:"number"`
	Begin                       string                 `json:"begin"`
	Created                     string                 `json:"created"`
	End                         string                 `json:"end"`
	Modified                    string                 `json:"modified"`
	ExternalDesc                string                 `json:"external_desc"`
	Updates                     []incidentUpdateSchema `json:"updates"`
	MostRecentUpdate            *incidentUpdateSchema  `json:"most_recent_update"`
	StatusImpact                string                 `json:"status_impact"`
	Severity                    string                 `json:"severity"`
	ServiceKey                  string                 `json:"service_key"`
	ServiceName                 string                 `json:"service_name"`
	AffectedProducts            []productSchema        `json:"affected_products"`
	URI                         string                 `json:"uri"`
	CurrentlyAffectedLocations  []locationSchema       `json:"currently_affected_locations"`
	PreviouslyAffectedLocations []locationSchema       `json:"previously_affected_locations"`
}

type incidentUpdateSchema struct {
	Created           string           `json:"created"`
	Modified          string           `json:"modified"`
	When              string           `json:"when"`
	Text              string           `json:"text"`
	Status            string           `json:"status"`
	AffectedLocations []locationSchema `json:"affected_locations"`
}

type productSchema struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	CurrentTitle string `json:"current_title"`
}

type locationSchema struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func TestStatusResponseSchema(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("testdata/status*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no testdata/status*.json files found")
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}

			// Strict unmarshal: fails if Google Service Health added fields we haven't mapped.
			var incidents []incidentSchema
			dec := json.NewDecoder(strings.NewReader(string(data)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&incidents); err != nil {
				t.Fatalf(
					"unknown or changed fields in status response: %v\n"+
						"Update incidentSchema struct and testdata to match the new schema.",
					err,
				)
			}

			if len(incidents) == 0 {
				t.Fatal("incidents array is empty")
			}
			for i, inc := range incidents {
				if inc.ID == "" {
					t.Errorf("incidents[%d].id is empty", i)
				}
				if inc.Severity == "" {
					t.Errorf("incidents[%d].severity is empty", i)
				}
				if inc.StatusImpact == "" {
					t.Errorf("incidents[%d].status_impact is empty", i)
				}
			}
		})
	}
}

func TestFeedForPlan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		planTier string
		want     Feed
	}{
		{name: "empty", planTier: "", want: FeedNone},
		{name: "Free", planTier: "Free", want: FeedNone},
		{name: "Google AI Plus", planTier: "Google AI Plus", want: FeedNone},
		{name: "Google AI Pro", planTier: "Google AI Pro", want: FeedNone},
		{name: "Google AI Ultra", planTier: "Google AI Ultra", want: FeedNone},
		{name: "short Pro", planTier: "Pro", want: FeedNone},
		{name: "Gemini Enterprise", planTier: "Gemini Enterprise", want: FeedCloud},
		{name: "Google Antigravity for enterprises", planTier: "Google Antigravity for enterprises", want: FeedCloud},
		{name: "Google Cloud Project PAYG", planTier: "Google Cloud Project Pay As You Go", want: FeedCloud},
		{name: "Vertex", planTier: "Vertex AI", want: FeedCloud},
		{name: "Team Standard", planTier: "Team Standard", want: FeedWorkspace},
		{name: "Team Premium", planTier: "Team Premium", want: FeedWorkspace},
		{name: "Google Workspace", planTier: "Google Workspace", want: FeedWorkspace},
		{name: "Workspace PAYG", planTier: "Workspace Pay-As-You-Go", want: FeedWorkspace},
		{name: "Gemini for business", planTier: "Gemini for business", want: FeedWorkspace},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := FeedForPlan(tt.planTier)
			if got != tt.want {
				t.Errorf("FeedForPlan(%q) = %q, want %q", tt.planTier, got, tt.want)
			}
		})
	}
}

func TestEvaluateIncidents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		feed      Feed
		incidents []incident
		want      Response
	}{
		{
			name:      "empty list returns none",
			feed:      FeedCloud,
			incidents: nil,
			want:      Response{Indicator: "none", URL: cloudDashboardURL},
		},
		{
			name: "resolved incident is ignored",
			feed: FeedCloud,
			incidents: []incident{{
				End:              "2026-10-20T12:08:00+00:00",
				Severity:         "high",
				StatusImpact:     "SERVICE_OUTAGE",
				AffectedProducts: []affectedProduct{{ID: "Z0FZJAMvEB4j3NbCJs6B"}},
			}},
			want: Response{Indicator: "none", URL: cloudDashboardURL},
		},
		{
			name: "unrelated product is ignored",
			feed: FeedCloud,
			incidents: []incident{{
				Severity:         "high",
				StatusImpact:     "SERVICE_OUTAGE",
				ServiceKey:       "unrelated",
				AffectedProducts: []affectedProduct{{ID: "unrelated"}},
			}},
			want: Response{Indicator: "none", URL: cloudDashboardURL},
		},
		{
			name: "active Cloud Antigravity low maps to minor",
			feed: FeedCloud,
			incidents: []incident{{
				Severity:         "low",
				StatusImpact:     "SERVICE_INFORMATION",
				ExternalDesc:     "Elevated latency on Antigravity",
				AffectedProducts: []affectedProduct{{ID: "hZpxrZf6wIdajCN6y30V"}},
			}},
			want: Response{
				Indicator:   "minor",
				Description: "Elevated latency on Antigravity",
				URL:         cloudDashboardURL,
			},
		},
		{
			name: "active Cloud Vertex Gemini medium maps to major",
			feed: FeedCloud,
			incidents: []incident{{
				Severity:         "medium",
				StatusImpact:     "SERVICE_DISRUPTION",
				ExternalDesc:     "Vertex Gemini disruption",
				AffectedProducts: []affectedProduct{{ID: "Z0FZJAMvEB4j3NbCJs6B"}},
			}},
			want: Response{
				Indicator:   "major",
				Description: "Vertex Gemini disruption",
				URL:         cloudDashboardURL,
			},
		},
		{
			name: "active Cloud Gemini Enterprise high maps to critical",
			feed: FeedCloud,
			incidents: []incident{{
				Severity:     "high",
				StatusImpact: "SERVICE_OUTAGE",
				ServiceKey:   "cxUh24jPxEXgyRlaVhuk",
				ServiceName:  "Gemini Enterprise",
			}},
			want: Response{
				Indicator:   "critical",
				Description: "Gemini Enterprise",
				URL:         cloudDashboardURL,
			},
		},
		{
			name: "picks highest severity across multiple active incidents",
			feed: FeedCloud,
			incidents: []incident{
				{
					Severity:         "low",
					ExternalDesc:     "Minor issue",
					AffectedProducts: []affectedProduct{{ID: "Z0FZJAMvEB4j3NbCJs6B"}},
				},
				{
					Severity:         "high",
					ExternalDesc:     "Major outage",
					AffectedProducts: []affectedProduct{{ID: "hZpxrZf6wIdajCN6y30V"}},
				},
				{
					Severity:         "medium",
					ExternalDesc:     "Disruption",
					AffectedProducts: []affectedProduct{{ID: "cxUh24jPxEXgyRlaVhuk"}},
				},
			},
			want: Response{
				Indicator:   "critical",
				Description: "Major outage",
				URL:         cloudDashboardURL,
			},
		},
		{
			name: "active Workspace Gemini incident matches Workspace feed",
			feed: FeedWorkspace,
			incidents: []incident{{
				Severity:         "medium",
				StatusImpact:     "SERVICE_DISRUPTION",
				ExternalDesc:     "Gemini Workspace disruption",
				AffectedProducts: []affectedProduct{{ID: "npdyhgECDJ6tB66MxXyo"}},
			}},
			want: Response{
				Indicator:   "major",
				Description: "Gemini Workspace disruption",
				URL:         workspaceDashboardURL,
			},
		},
		{
			name: "Workspace Gemini incident ignored when checking Cloud feed",
			feed: FeedCloud,
			incidents: []incident{{
				Severity:         "high",
				AffectedProducts: []affectedProduct{{ID: "npdyhgECDJ6tB66MxXyo"}},
			}},
			want: Response{Indicator: "none", URL: cloudDashboardURL},
		},
		{
			name: "fallback to status_impact when severity is empty",
			feed: FeedWorkspace,
			incidents: []incident{{
				StatusImpact:     "SERVICE_OUTAGE",
				ExternalDesc:     "Outage without severity field",
				AffectedProducts: []affectedProduct{{ID: "npdyhgECDJ6tB66MxXyo"}},
			}},
			want: Response{
				Indicator:   "critical",
				Description: "Outage without severity field",
				URL:         workspaceDashboardURL,
			},
		},
		{
			name: "FeedNone checks both Cloud and Workspace products",
			feed: FeedNone,
			incidents: []incident{{
				Severity:         "medium",
				ExternalDesc:     "Workspace Gemini issue",
				AffectedProducts: []affectedProduct{{ID: "npdyhgECDJ6tB66MxXyo"}},
			}},
			want: Response{
				Indicator:   "major",
				Description: "Workspace Gemini issue",
				URL:         workspaceDashboardURL,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := evaluateIncidents(tt.incidents, tt.feed)
			if *got != tt.want {
				t.Errorf("evaluateIncidents() = %+v, want %+v", *got, tt.want)
			}
		})
	}
}

func TestReadResponse(t *testing.T) {
	t.Parallel()

	t.Run("testdata status.json resolves to none", func(t *testing.T) {
		t.Parallel()

		got, err := ReadResponse("testdata/status.json")
		if err != nil {
			t.Fatalf("ReadResponse() error = %v", err)
		}
		if got.Indicator != "none" {
			t.Errorf("Indicator = %q, want %q", got.Indicator, "none")
		}
	})

	t.Run("testdata status_workspace.json resolves to none", func(t *testing.T) {
		t.Parallel()

		got, err := ReadResponse("testdata/status_workspace.json")
		if err != nil {
			t.Fatalf("ReadResponse() error = %v", err)
		}
		if got.Indicator != "none" {
			t.Errorf("Indicator = %q, want %q", got.Indicator, "none")
		}
	})

	t.Run("active incident file returns indicator and URL", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "active.json")
		payload := `[{"severity":"medium","status_impact":"SERVICE_DISRUPTION",` +
			`"external_desc":"Active disruption","affected_products":[{"id":"Z0FZJAMvEB4j3NbCJs6B"}]}]`
		if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := ReadResponse(path)
		if err != nil {
			t.Fatalf("ReadResponse() error = %v", err)
		}
		want := Response{
			Indicator:   "major",
			Description: "Active disruption",
			URL:         cloudDashboardURL,
		}
		if *got != want {
			t.Errorf("ReadResponse() = %+v, want %+v", *got, want)
		}
	})
}

func TestReadStatusCache(t *testing.T) {
	t.Parallel()

	t.Run("valid cache returns status", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "status.json")

		entry := cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      &Response{Indicator: "minor", Description: "Degraded", URL: cloudDashboardURL},
		}
		jsonfile.Write(cachePath, entry)

		got, _, err := readCache(cachePath, FeedCloud)
		if err != nil {
			t.Fatalf("readCache() error = %v", err)
		}
		if got.Indicator != "minor" {
			t.Errorf("readCache().Indicator = %q, want %q", got.Indicator, "minor")
		}
	})

	t.Run("feed mismatch returns error", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "status.json")

		entry := cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      &Response{Indicator: "minor", URL: cloudDashboardURL},
		}
		jsonfile.Write(cachePath, entry)

		_, stale, err := readCache(cachePath, FeedWorkspace)
		if err == nil {
			t.Error("readCache() error = nil, want feed mismatch error")
		}
		if stale != nil {
			t.Errorf("readCache() stale = %+v, want nil on feed mismatch", stale)
		}
	})

	t.Run("expired cache returns stale data and error", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "status.json")

		entry := cacheEntry{
			Timestamp: time.Now().Add(-ttlOK - time.Second).Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      &Response{Indicator: "minor"},
		}
		jsonfile.Write(cachePath, entry)

		_, stale, err := readCache(cachePath, FeedCloud)
		if !errors.Is(err, errCacheExpired) {
			t.Errorf("readCache() error = %v, want %v", err, errCacheExpired)
		}
		if stale == nil || stale.Indicator != "minor" {
			t.Errorf("readCache() stale = %+v, want indicator=minor", stale)
		}
	})

	t.Run("very old expired cache drops stale data", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "status.json")

		entry := cacheEntry{
			Timestamp: time.Now().Add(-maxStaleAge - time.Minute).Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      &Response{Indicator: "major"},
		}
		jsonfile.Write(cachePath, entry)

		_, stale, err := readCache(cachePath, FeedCloud)
		if !errors.Is(err, errCacheExpired) {
			t.Errorf("readCache() error = %v, want %v", err, errCacheExpired)
		}
		if stale != nil {
			t.Errorf("readCache() stale = %+v, want nil past maxStaleAge", stale)
		}
	})

	t.Run("failed cache within TTL returns cached failure sentinel", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "status.json")

		entry := cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        false,
			Feed:      FeedWorkspace,
		}
		jsonfile.Write(cachePath, entry)

		_, _, err := readCache(cachePath, FeedWorkspace)
		if !errors.Is(err, errCachedFailure) {
			t.Errorf("readCache() error = %v, want %v", err, errCachedFailure)
		}
	})

	t.Run("expired failure returns cache expired", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "status.json")

		entry := cacheEntry{
			Timestamp: time.Now().Add(-ttlFail - time.Second).Unix(),
			OK:        false,
			Feed:      FeedWorkspace,
		}
		jsonfile.Write(cachePath, entry)

		_, _, err := readCache(cachePath, FeedWorkspace)
		if !errors.Is(err, errCacheExpired) {
			t.Errorf("readCache() error = %v, want %v", err, errCacheExpired)
		}
	})

	t.Run("ok cache with nil data returns error", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "status.json")

		entry := cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      nil,
		}
		jsonfile.Write(cachePath, entry)

		_, _, err := readCache(cachePath, FeedCloud)
		if err == nil {
			t.Error("readCache() error = nil, want error for nil data")
		}
	})
}

func TestFetch(t *testing.T) {
	ctx := context.Background()

	t.Run("consumer plan skips network and returns nil", func(t *testing.T) {
		called := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		origCloud := cloudIncidentsURL
		origWorkspace := workspaceIncidentsURL
		cloudIncidentsURL = srv.URL
		workspaceIncidentsURL = srv.URL
		t.Cleanup(func() {
			cloudIncidentsURL = origCloud
			workspaceIncidentsURL = origWorkspace
		})

		got, err := Fetch(ctx, "Google AI Pro", filepath.Join(t.TempDir(), "status.json"))
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if got != nil {
			t.Errorf("Fetch() = %+v, want nil", got)
		}
		if called {
			t.Error("consumer plan unexpectedly hit status API")
		}
	})

	t.Run("cache hit indicator none returns nil", func(t *testing.T) {
		cachePath := filepath.Join(t.TempDir(), "status.json")
		jsonfile.Write(cachePath, cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      &Response{Indicator: "none", URL: cloudDashboardURL},
		})

		got, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if got != nil {
			t.Errorf("Fetch() = %+v, want nil for operational status", got)
		}
	})

	t.Run("cache hit indicator minor returns response", func(t *testing.T) {
		cachePath := filepath.Join(t.TempDir(), "status.json")
		jsonfile.Write(cachePath, cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        true,
			Feed:      FeedWorkspace,
			Data:      &Response{Indicator: "minor", URL: workspaceDashboardURL},
		})

		got, err := Fetch(ctx, "Team Standard", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if got == nil || got.Indicator != "minor" || got.URL != workspaceDashboardURL {
			t.Errorf("Fetch() = %+v, want indicator=minor url=%s", got, workspaceDashboardURL)
		}
	})

	t.Run("cached failure returns nil nil", func(t *testing.T) {
		cachePath := filepath.Join(t.TempDir(), "status.json")
		jsonfile.Write(cachePath, cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        false,
			Feed:      FeedCloud,
		})

		got, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if got != nil {
			t.Errorf("Fetch() = %+v, want nil for cached failure", got)
		}
	})

	t.Run("cache miss Cloud feed returns operational", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `[{"end":"2026-10-20T12:08:00Z","severity":"high",`+
				`"affected_products":[{"id":"Z0FZJAMvEB4j3NbCJs6B"}]}]`)
		}))
		defer srv.Close()

		orig := cloudIncidentsURL
		cloudIncidentsURL = srv.URL
		t.Cleanup(func() { cloudIncidentsURL = orig })

		got, err := Fetch(ctx, "Gemini Enterprise", filepath.Join(t.TempDir(), "status.json"))
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if got != nil {
			t.Errorf("Fetch() = %+v, want nil for resolved incident", got)
		}
	})

	t.Run("cache miss Workspace feed returns major", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `[{"severity":"medium","status_impact":"SERVICE_DISRUPTION",`+
				`"external_desc":"Gemini issue","affected_products":[{"id":"npdyhgECDJ6tB66MxXyo"}]}]`)
		}))
		defer srv.Close()

		orig := workspaceIncidentsURL
		workspaceIncidentsURL = srv.URL
		t.Cleanup(func() { workspaceIncidentsURL = orig })

		got, err := Fetch(ctx, "Team Premium", filepath.Join(t.TempDir(), "status.json"))
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		want := Response{
			Indicator:   "major",
			Description: "Gemini issue",
			URL:         workspaceDashboardURL,
		}
		if got == nil || *got != want {
			t.Errorf("Fetch() = %+v, want %+v", got, want)
		}
	})

	t.Run("cache miss API failure writes failure cache", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		orig := cloudIncidentsURL
		cloudIncidentsURL = srv.URL
		t.Cleanup(func() { cloudIncidentsURL = orig })

		cachePath := filepath.Join(t.TempDir(), "status.json")
		_, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err == nil {
			t.Fatal("Fetch() error = nil, want error")
		}

		// Subsequent call within ttlFail should return nil, nil from failure cache.
		got, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err != nil {
			t.Fatalf("second Fetch() error = %v, want nil (cached failure)", err)
		}
		if got != nil {
			t.Errorf("second Fetch() = %+v, want nil", got)
		}
	})

	t.Run("active lock returns stale incident without duplicate fetch", func(t *testing.T) {
		called := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		orig := cloudIncidentsURL
		cloudIncidentsURL = srv.URL
		t.Cleanup(func() { cloudIncidentsURL = orig })

		cachePath := filepath.Join(t.TempDir(), "status.json")
		jsonfile.Write(cachePath, cacheEntry{
			Timestamp: time.Now().Add(-ttlOK - time.Second).Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      &Response{Indicator: "major", Description: "Disruption", URL: cloudDashboardURL},
		})
		if err := os.WriteFile(cachePath+".lock", nil, 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if called {
			t.Error("Fetch() hit API while lock was held")
		}
		if got == nil || got.Indicator != "major" {
			t.Errorf("Fetch() = %+v, want stale major incident", got)
		}
	})

	t.Run("transient failure clears stale incident", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		orig := cloudIncidentsURL
		cloudIncidentsURL = srv.URL
		t.Cleanup(func() { cloudIncidentsURL = orig })

		cachePath := filepath.Join(t.TempDir(), "status.json")
		jsonfile.Write(cachePath, cacheEntry{
			Timestamp: time.Now().Add(-ttlOK - time.Second).Unix(),
			OK:        true,
			Feed:      FeedCloud,
			Data:      &Response{Indicator: "major", Description: "Disruption", URL: cloudDashboardURL},
		})

		got, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err == nil {
			t.Fatal("Fetch() error = nil, want error")
		}
		if got != nil {
			t.Errorf("Fetch() = %+v, want nil on transient failure", got)
		}

		got2, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err != nil || got2 != nil {
			t.Errorf("second Fetch() = (%+v, %v), want (nil, nil)", got2, err)
		}
	})

	t.Run("unwritable cache dir fails closed without fetching", func(t *testing.T) {
		called := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		orig := cloudIncidentsURL
		cloudIncidentsURL = srv.URL
		t.Cleanup(func() { cloudIncidentsURL = orig })

		cachePath := filepath.Join(t.TempDir(), "missing-dir", "status.json")
		got, err := Fetch(ctx, "Gemini Enterprise", cachePath)
		if err != nil || got != nil {
			t.Fatalf("Fetch() = (%+v, %v), want (nil, nil)", got, err)
		}
		if called {
			t.Error("Fetch() hit API when lock could not be created")
		}
	})

	t.Run("FetchAsync skips consumer plan", func(t *testing.T) {
		var wg sync.WaitGroup
		var out *Response
		FetchAsync(ctx, "Google AI Pro", filepath.Join(t.TempDir(), "status.json"), &wg, &out)
		wg.Wait()
		if out != nil {
			t.Errorf("FetchAsync() out = %+v, want nil", out)
		}
	})
}
