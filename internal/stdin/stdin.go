// Package stdin parses the JSON payload piped to agyline by Antigravity CLI.
package stdin

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
)

// QuotaBucket is a single quota bucket entry from agy's stdin JSON.
type QuotaBucket struct {
	RemainingFraction *float64 `json:"remaining_fraction"`
	RemainingAmount   *float64 `json:"remaining_amount"`
	ResetTime         string   `json:"reset_time"`
	ResetInSeconds    *int64   `json:"reset_in_seconds"`
	Disabled          bool     `json:"disabled"`
}

// UsedPercentage converts RemainingFraction to used percent in [0, 100], or nil when unavailable.
func (b QuotaBucket) UsedPercentage() *float64 {
	if b.RemainingFraction == nil {
		return nil
	}
	pct := max(0.0, min(100.0, (1-*b.RemainingFraction)*100))
	return &pct
}

// Model holds active model metadata from agy's stdin JSON.
type Model struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Effort      string `json:"effort"`
}

// Cost holds estimated session spend from agy's stdin JSON.
type Cost struct {
	TotalUSD    float64 `json:"total_usd"`
	SubagentUSD float64 `json:"subagent_usd"`
	Estimated   bool    `json:"estimated"`
}

// CurrentUsage holds token counts for the latest model request from agy's stdin JSON.
type CurrentUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

// VCS holds version-control metadata from agy's stdin JSON.
type VCS struct {
	Type   string `json:"type"`
	Branch string `json:"branch"`
	Dirty  bool   `json:"dirty"`
}

// Data is the JSON structure received from Antigravity CLI via stdin.
// See payload in stdin_test.go for the full schema.
type Data struct {
	Cwd           string `json:"cwd"`
	Model         *Model `json:"model"`
	ContextWindow struct {
		ContextWindowSize int           `json:"context_window_size"`
		TotalInputTokens  *int          `json:"total_input_tokens"`
		UsedPercentage    *float64      `json:"used_percentage"`
		CurrentUsage      *CurrentUsage `json:"current_usage"`
	} `json:"context_window"`
	Exceeds200kTokens *bool                  `json:"exceeds_200k_tokens"`
	ConversationTitle string                 `json:"conversation_title"`
	VCS               *VCS                   `json:"vcs"`
	CycleMode         string                 `json:"cycle_mode"`
	PlanTier          string                 `json:"plan_tier"`
	Quota             map[string]QuotaBucket `json:"quota"`
	Cost              *Cost                  `json:"cost"`
}

// Parse unmarshals the Antigravity CLI stdin JSON.
func Parse(input []byte) (Data, error) {
	var data Data
	if err := json.Unmarshal(input, &data); err != nil {
		return Data{}, fmt.Errorf("parse stdin JSON: %w", err)
	}
	return data, nil
}

// PlanLabel returns a concise plan label by stripping the "Google AI " prefix.
func (d Data) PlanLabel() string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(d.PlanTier), "Google AI "))
}

// ModelName returns the display name of the active model.
// When showEffort is false, any trailing "(<effort>)" suffix matching Model.Effort
// is stripped; models without an effort field (e.g. "Orchestrator (Neon)") stay intact.
// When showEffort is true and Model.Effort is set, the lowercase effort is shown in parentheses.
func (d Data) ModelName(showEffort bool) string {
	if d.Model == nil || d.Model.DisplayName == "" {
		return ""
	}
	name := d.Model.DisplayName
	effort := strings.ToLower(strings.TrimSpace(d.Model.Effort))
	if effort == "" {
		return name
	}

	suffix := " (" + effort + ")"
	if len(name) > len(suffix) && strings.EqualFold(name[len(name)-len(suffix):], suffix) {
		name = name[:len(name)-len(suffix)]
	}
	if showEffort {
		return name + suffix
	}
	return name
}

// ContextPct returns the share of the full context window in use, in percent, or nil when unknown.
func (d Data) ContextPct() *float64 {
	cw := d.ContextWindow
	if cw.TotalInputTokens == nil || cw.ContextWindowSize <= 0 {
		return nil
	}
	pct := float64(*cw.TotalInputTokens) / float64(cw.ContextWindowSize) * 100
	return &pct
}

// CompactWindow returns the auto-compact window in tokens, at most the context window, or 0 when unknown.
// agy's used_percentage is relative to it.
func (d Data) CompactWindow() int {
	cw := d.ContextWindow
	if cw.TotalInputTokens == nil || *cw.TotalInputTokens <= 0 ||
		cw.UsedPercentage == nil || *cw.UsedPercentage <= 0 ||
		cw.ContextWindowSize <= 0 {
		return 0
	}
	return min(int(math.Round(float64(*cw.TotalInputTokens) / *cw.UsedPercentage * 100)), cw.ContextWindowSize)
}

// Exceeds200k reports whether the conversation context has exceeded 200,000 tokens.
func (d Data) Exceeds200k() bool {
	return d.Exceeds200kTokens != nil && *d.Exceeds200kTokens
}

// ActiveQuota returns the 5-hour and weekly quota buckets for the active model's group.
// Gemini models use "gemini-5h" and "gemini-weekly"; third-party models use "3p-5h" and "3p-weekly".
// Disabled buckets or buckets without RemainingFraction are returned as nil.
func (d Data) ActiveQuota() (fiveHour, weekly *QuotaBucket) {
	if len(d.Quota) == 0 || d.Model == nil || d.Model.ID == "" {
		return nil, nil
	}

	prefix := "3p"
	if strings.HasPrefix(strings.ToLower(d.Model.ID), "gemini") {
		prefix = "gemini"
	}

	return d.activeBucket(prefix + "-5h"), d.activeBucket(prefix + "-weekly")
}

// activeBucket returns a copy of the named quota bucket if present, enabled, and fractional.
func (d Data) activeBucket(key string) *QuotaBucket {
	b, ok := d.Quota[key]
	if !ok || b.Disabled || b.RemainingFraction == nil {
		return nil
	}
	return &b
}

// CostUSD returns the total estimated session cost in USD, or 0 when unavailable.
func (d Data) CostUSD() float64 {
	if d.Cost == nil {
		return 0
	}
	return d.Cost.TotalUSD
}

// GitBranch returns the git branch from stdin VCS metadata, or "" when absent
// or when VCS.Type indicates a non-git system.
func (d Data) GitBranch() string {
	if d.VCS == nil {
		return ""
	}
	vcsType := strings.TrimSpace(d.VCS.Type)
	if vcsType != "" && !strings.EqualFold(vcsType, "git") {
		return ""
	}
	return strings.TrimSpace(d.VCS.Branch)
}

// CacheMiss reports whether the latest request missed the prompt cache,
// and logs the token counts when debug logging is enabled.
func (d Data) CacheMiss() bool {
	cu := d.ContextWindow.CurrentUsage
	if cu == nil {
		return false
	}
	total := cu.InputTokens + cu.CacheCreationInputTokens + cu.CacheReadInputTokens
	if total <= 0 || cu.CacheReadInputTokens > 0 {
		return false
	}
	log.Printf(
		"prompt_cache: cold (input=%d, cache_creation=%d, total=%d)",
		cu.InputTokens,
		cu.CacheCreationInputTokens,
		total,
	)
	return true
}
