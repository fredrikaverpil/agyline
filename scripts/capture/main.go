// Command capture reads the latest agyline -debug stdin snapshot, fetches
// Google Service Health and GitHub release snapshots, sanitizes sensitive
// fields, and saves them under internal/*/testdata/.
//
// Prerequisites: agyline must have run with -debug at least once so that
// /tmp/agyline/stdin.json exists.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fredrikaverpil/agyline/internal/paths"
)

const (
	ioTimeout = 5 * time.Second

	cloudIncidentsURL     = "https://status.cloud.google.com/incidents.json"
	workspaceIncidentsURL = "https://www.google.com/appsstatus/dashboard/incidents.json"
	releaseURL            = "https://api.github.com/repos/fredrikaverpil/agyline/releases/latest"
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

func main() {
	stdinFile := flag.String("stdin-file", paths.CacheFile("stdin.json"), "path to debug stdin snapshot")
	flag.Parse()

	if err := capture(context.Background(), *stdinFile); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func capture(ctx context.Context, stdinPath string) error {
	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working dir: %w", err)
	}

	rawBytes, err := os.ReadFile(stdinPath)
	if err != nil {
		return fmt.Errorf("read stdin snapshot %s: %w — run agyline with -debug first", stdinPath, err)
	}

	var meta struct {
		PlanTier string `json:"plan_tier"`
		Model    *struct {
			ID string `json:"id"`
		} `json:"model"`
	}
	if err := json.Unmarshal(rawBytes, &meta); err != nil {
		return fmt.Errorf("parse stdin JSON: %w", err)
	}

	var m map[string]any
	if err := json.Unmarshal(rawBytes, &m); err != nil {
		return fmt.Errorf("parse stdin JSON map: %w", err)
	}
	sanitizePayload(m)

	var modelID string
	if meta.Model != nil {
		modelID = meta.Model.ID
	}
	filename := fmt.Sprintf("stdin_%s_%s.json", planSlug(meta.PlanTier), modelSlug(modelID))
	stdinPathOut := filepath.Join(dir, "internal", "stdin", "testdata", filename)
	if err := writeJSONFile(stdinPathOut, m); err != nil {
		return err
	}
	fmt.Printf("saved %s\n", stdinPathOut)

	captureStatusFeed(
		ctx,
		cloudIncidentsURL,
		cloudProductIDs,
		filepath.Join(dir, "internal", "status", "testdata", "status.json"),
	)
	captureStatusFeed(
		ctx,
		workspaceIncidentsURL,
		workspaceProductIDs,
		filepath.Join(dir, "internal", "status", "testdata", "status_workspace.json"),
	)
	captureRelease(ctx, filepath.Join(dir, "internal", "update", "testdata", "release.json"))

	return nil
}

// captureStatusFeed fetches a Google Service Health feed and saves a single
// representative incident (preferring tracked product IDs) to outPath.
func captureStatusFeed(ctx context.Context, url string, productIDs map[string]bool, outPath string) {
	incidents, err := fetchJSONSlice(ctx, url)
	if err != nil {
		fmt.Printf("skipping status capture (%s): %v\n", filepath.Base(outPath), err)
		return
	}
	selected := pickIncident(incidents, productIDs)
	if selected == nil {
		fmt.Printf("skipping status capture (%s): empty feed\n", filepath.Base(outPath))
		return
	}
	if err := writeJSONFile(outPath, []map[string]any{selected}); err != nil {
		fmt.Printf("skipping status capture (%s): %v\n", filepath.Base(outPath), err)
		return
	}
	fmt.Printf("saved %s\n", outPath)
}

// captureRelease fetches the latest GitHub release tag and writes release.json.
func captureRelease(ctx context.Context, outPath string) {
	release, err := fetchReleaseJSON(ctx)
	if err != nil {
		fmt.Printf("skipping release capture: %v\n", err)
		return
	}
	tagName, _ := release["tag_name"].(string)
	if tagName == "" {
		fmt.Printf("skipping release capture: no tag_name in response\n")
		return
	}
	if err := writeJSONFile(outPath, map[string]string{"tag_name": tagName}); err != nil {
		fmt.Printf("skipping release capture: %v\n", err)
		return
	}
	fmt.Printf("saved %s\n", outPath)
}

// writeJSONFile pretty-prints v as indented JSON with a trailing newline.
func writeJSONFile(outPath string, v any) error {
	formatted, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("format JSON for %s: %w", outPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("create dir for %s: %w", outPath, err)
	}
	if err := os.WriteFile(outPath, append(formatted, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	return nil
}

// sanitizePayload replaces sensitive fields in an agy stdin payload map in place.
func sanitizePayload(m map[string]any) {
	// Identity.
	setIfNonEmpty(m, "session_id", "sanitized-session-id")
	setIfNonEmpty(m, "conversation_id", "sanitized-conversation-id")
	setIfNonEmpty(m, "conversation_title", "sanitized-conversation-title")
	setIfNonEmpty(m, "email", "sanitized-email")

	// Paths.
	setIfNonEmpty(m, "transcript_path", "/sanitized/transcript.jsonl")
	setIfNonEmpty(m, "cwd", "/sanitized/project")
	if ws, ok := m["workspace"].(map[string]any); ok {
		setIfNonEmpty(ws, "current_dir", "/sanitized/project")
		setIfNonEmpty(ws, "project_dir", "/sanitized/project")
	}

	// VCS.
	if vcs, ok := m["vcs"].(map[string]any); ok {
		setIfNonEmpty(vcs, "branch", "main")
	}

	// Agent and subagents.
	if agent, ok := m["agent"].(map[string]any); ok {
		setIfNonEmpty(agent, "name", "sanitized-agent")
	}
	if subagents, ok := m["subagents"].([]any); ok {
		for _, raw := range subagents {
			if sub, ok := raw.(map[string]any); ok {
				setIfNonEmpty(sub, "name", "sanitized-subagent")
				setIfNonEmpty(sub, "role", "sanitized-role")
			}
		}
	}

	// Cost.
	if cost, ok := m["cost"].(map[string]any); ok {
		if _, ok := cost["total_usd"]; ok {
			cost["total_usd"] = 0
		}
		if _, ok := cost["subagent_usd"]; ok {
			cost["subagent_usd"] = 0
		}
	}
}

// setIfNonEmpty overwrites m[key] only when key exists as a non-empty string.
func setIfNonEmpty(m map[string]any, key, value string) {
	if s, ok := m[key].(string); ok && s != "" {
		m[key] = value
	}
}

// planSlug turns an agy plan_tier into a lowercase filename token.
func planSlug(planTier string) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(planTier), "Google AI "))
	s = sanitizeSlug(s)
	if s == "" {
		return "unknown"
	}
	return s
}

// modelSlug extracts a concise filename token from an agy model ID.
func modelSlug(id string) string {
	lower := strings.ToLower(strings.TrimSpace(id))
	if strings.Contains(lower, "orchestrator") {
		for _, planner := range []string{"neon", "carbon", "argon", "opus"} {
			if strings.Contains(lower, planner) {
				return "orchestrator_" + planner
			}
		}
		return "orchestrator"
	}
	for _, family := range []string{"neon", "helium", "carbon", "hydrogen", "argon", "opus", "sonnet", "haiku"} {
		if strings.Contains(lower, family) {
			return family
		}
	}
	s := sanitizeSlug(lower)
	if s == "" {
		return "unknown"
	}
	return s
}

// sanitizeSlug converts s to a lowercase underscore-separated token.
func sanitizeSlug(s string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevUnderscore = false
		case !prevUnderscore && b.Len() > 0:
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

// pickIncident selects the first incident matching any tracked product ID,
// falling back to the first incident in the slice.
func pickIncident(incidents []map[string]any, productIDs map[string]bool) map[string]any {
	if len(incidents) == 0 {
		return nil
	}
	for _, inc := range incidents {
		if incidentMatchesProducts(inc, productIDs) {
			return inc
		}
	}
	return incidents[0]
}

// incidentMatchesProducts reports whether a raw incident map references any ID in productIDs.
func incidentMatchesProducts(inc map[string]any, productIDs map[string]bool) bool {
	if key, ok := inc["service_key"].(string); ok && productIDs[key] {
		return true
	}
	products, ok := inc["affected_products"].([]any)
	if !ok {
		return false
	}
	for _, raw := range products {
		p, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := p["id"].(string); ok && productIDs[id] {
			return true
		}
	}
	return false
}

// fetchJSONSlice fetches a JSON array of objects from url.
func fetchJSONSlice(ctx context.Context, url string) ([]map[string]any, error) {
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
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	var items []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return items, nil
}

// fetchReleaseJSON fetches the latest GitHub release response as a generic map.
func fetchReleaseJSON(ctx context.Context) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "agyline")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return m, nil
}
