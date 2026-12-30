package stdin

import (
	"encoding/json"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// payload is the complete JSON schema received from Antigravity CLI via stdin.
// This struct documents every known field and is used in tests with
// DisallowUnknownFields to detect when agy adds new fields.
// Update this struct and testdata/*.json when the payload changes.
type payload struct {
	Cwd               string `json:"cwd"`
	SessionID         string `json:"session_id"`
	ConversationID    string `json:"conversation_id"`
	ConversationTitle string `json:"conversation_title"`
	TranscriptPath    string `json:"transcript_path"`
	Model             *Model `json:"model"`
	Workspace         struct {
		CurrentDir string `json:"current_dir"`
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
	Version       string `json:"version"`
	ContextWindow struct {
		TotalInputTokens    int           `json:"total_input_tokens"`
		TotalOutputTokens   int           `json:"total_output_tokens"`
		ContextWindowSize   int           `json:"context_window_size"`
		UsedPercentage      *float64      `json:"used_percentage"`
		RemainingPercentage *float64      `json:"remaining_percentage"`
		CurrentUsage        *CurrentUsage `json:"current_usage"`
	} `json:"context_window"`
	Exceeds200kTokens *bool `json:"exceeds_200k_tokens"`
	Agent             *struct {
		Name string `json:"name"`
	} `json:"agent"`
	Product    string                 `json:"product"`
	Quota      map[string]QuotaBucket `json:"quota"`
	AgentState string                 `json:"agent_state"`
	VCS        *VCS                   `json:"vcs"`
	CycleMode  string                 `json:"cycle_mode"`
	Sandbox    *struct {
		Enabled bool `json:"enabled"`
	} `json:"sandbox"`
	Subagents []struct {
		Name   string `json:"name"`
		Role   string `json:"role"`
		Status string `json:"status"`
	} `json:"subagents"`
	ArtifactCount           int    `json:"artifact_count"`
	PlanTier                string `json:"plan_tier"`
	Email                   string `json:"email"`
	PendingInputCount       int    `json:"pending_input_count"`
	ToolConfirmationPending bool   `json:"tool_confirmation_pending"`
	TaskCount               int    `json:"task_count"`
	TerminalWidth           int    `json:"terminal_width"`
	Vim                     *struct {
		Mode string `json:"mode"`
	} `json:"vim"`
	Cost *Cost `json:"cost"`
}

func TestIsGitRepo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data Data
		want bool
	}{
		{name: "nil VCS", data: Data{}, want: false},
		{name: "empty type", data: Data{VCS: &VCS{}}, want: false},
		{name: "git", data: Data{VCS: &VCS{Type: "git"}}, want: true},
		{name: "git uppercase with whitespace", data: Data{VCS: &VCS{Type: " GIT "}}, want: true},
		{name: "jj", data: Data{VCS: &VCS{Type: "jj"}}, want: false},
		{name: "hg", data: Data{VCS: &VCS{Type: "hg"}}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.data.IsGitRepo(); got != tt.want {
				t.Errorf("IsGitRepo() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestPayloadDiff compares all testdata files and reports which fields
// differ across them. Run with -v to see the full diff table.
func TestPayloadDiff(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("testdata/stdin_*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 2 {
		t.Skip("need at least two testdata files to compare")
	}

	type fileData struct {
		name   string
		fields map[string]any
	}
	payloads := make([]fileData, 0, len(files))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		payloads = append(payloads, fileData{
			name:   filepath.Base(f),
			fields: flattenJSON("", m),
		})
	}

	allKeys := map[string]struct{}{}
	for _, p := range payloads {
		for k := range p.fields {
			allKeys[k] = struct{}{}
		}
	}

	for key := range allKeys {
		values := make([]string, len(payloads))
		for i, p := range payloads {
			v, ok := p.fields[key]
			switch {
			case !ok:
				values[i] = "<missing>"
			case v == nil:
				values[i] = "<null>"
			default:
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatalf("marshal %s: %v", key, err)
				}
				s := string(b)
				if len(s) > 60 {
					s = s[:57] + "..."
				}
				values[i] = s
			}
		}
		allSame := true
		for _, v := range values[1:] {
			if v != values[0] {
				allSame = false
				break
			}
		}
		if !allSame {
			t.Logf("DIFF %s:", key)
			for i, p := range payloads {
				t.Logf("  %-50s %s", p.name, values[i])
			}
		}
	}
}

// flattenJSON recursively flattens a nested map into dot-separated key paths.
func flattenJSON(prefix string, m map[string]any) map[string]any {
	result := map[string]any{}
	for k, v := range m {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		if nested, ok := v.(map[string]any); ok {
			maps.Copy(result, flattenJSON(key, nested))
		} else {
			result[key] = v
		}
	}
	return result
}

func TestPayloadSchema(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("testdata/stdin_*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no testdata/stdin_*.json files found")
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}

			// Strict unmarshal: fails if agy added fields we haven't mapped.
			var p payload
			dec := json.NewDecoder(strings.NewReader(string(data)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&p); err != nil {
				t.Fatalf(
					"unknown or changed fields in stdin payload: %v\nUpdate payload struct and testdata to match the new schema.",
					err,
				)
			}

			if p.Cwd == "" {
				t.Error("cwd is empty")
			}
			if p.Model == nil || p.Model.DisplayName == "" {
				t.Error("model.display_name is empty")
			}
			if p.Version == "" {
				t.Error("version is empty")
			}
			if p.ContextWindow.ContextWindowSize == 0 {
				t.Error("context_window.context_window_size is 0")
			}
		})
	}
}

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		check   func(t *testing.T, got Data)
		wantErr bool
	}{
		{
			name: "valid with all fields",
			input: `{"cwd":"/home/user/project","plan_tier":"Google AI Pro","cycle_mode":"auto",` +
				`"conversation_title":"Refactor status line",` +
				`"model":{"id":"gemini-4-neon-high","display_name":"Gemini Neon (High)","effort":"high"},` +
				`"context_window":{"context_window_size":1048576,"total_input_tokens":262144,"used_percentage":51.2},` +
				`"exceeds_200k_tokens":true,` +
				`"vcs":{"type":"git"},` +
				`"cost":{"total_usd":1.25,"subagent_usd":0.25,"estimated":true}}`,
			check: func(t *testing.T, got Data) {
				t.Helper()
				if got.Cwd != "/home/user/project" {
					t.Errorf("Cwd = %q, want %q", got.Cwd, "/home/user/project")
				}
				if got.CycleMode != "auto" {
					t.Errorf("CycleMode = %q, want %q", got.CycleMode, "auto")
				}
				if got.ConversationTitle != "Refactor status line" {
					t.Errorf("ConversationTitle = %q, want %q", got.ConversationTitle, "Refactor status line")
				}
				if got.PlanLabel() != "Pro" {
					t.Errorf("PlanLabel() = %q, want %q", got.PlanLabel(), "Pro")
				}
				if got.ModelName(false) != "Gemini Neon" {
					t.Errorf("ModelName(false) = %q, want %q", got.ModelName(false), "Gemini Neon")
				}
				if got.ModelName(true) != "Gemini Neon (high)" {
					t.Errorf("ModelName(true) = %q, want %q", got.ModelName(true), "Gemini Neon (high)")
				}
				if got.ContextPct() == nil || *got.ContextPct() != 25.0 {
					t.Errorf("ContextPct() = %v, want 25.0", got.ContextPct())
				}
				if got.CompactWindow() != 512000 {
					t.Errorf("CompactWindow() = %d, want 512000", got.CompactWindow())
				}
				if !got.Exceeds200k() {
					t.Error("Exceeds200k() = false, want true")
				}
				if !got.IsGitRepo() {
					t.Error("IsGitRepo() = false, want true")
				}
				if got.CostUSD() != 1.25 {
					t.Errorf("CostUSD() = %v, want 1.25", got.CostUSD())
				}
			},
		},
		{
			name:  "null model, vcs, and exceeds_200k_tokens",
			input: `{"cwd":"/tmp","model":null,"vcs":null,"context_window":{},"exceeds_200k_tokens":null}`,
			check: func(t *testing.T, got Data) {
				t.Helper()
				if got.ModelName(false) != "" {
					t.Errorf("ModelName(false) = %q, want empty", got.ModelName(false))
				}
				if got.IsGitRepo() {
					t.Error("IsGitRepo() = true, want false")
				}
				if got.ContextPct() != nil {
					t.Errorf("ContextPct() = %v, want nil", *got.ContextPct())
				}
				if got.Exceeds200k() {
					t.Error("Exceeds200k() = true, want false")
				}
				if got.CostUSD() != 0 {
					t.Errorf("CostUSD() = %v, want 0", got.CostUSD())
				}
			},
		},
		{
			name: "extra unknown fields ignored",
			input: `{"cwd":"/tmp","model":{"id":"gemini-helium-low",` +
				`"display_name":"Gemini Helium (Low)","effort":"low"},"unknown_field":true}`,
			check: func(t *testing.T, got Data) {
				t.Helper()
				if got.ModelName(false) != "Gemini Helium" {
					t.Errorf("ModelName(false) = %q, want %q", got.ModelName(false), "Gemini Helium")
				}
			},
		},
		{
			name:    "invalid JSON",
			input:   `{not json}`,
			wantErr: true,
		},
		{
			name:    "empty input",
			input:   ``,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := Parse([]byte(tt.input))
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tt.check(t, got)
		})
	}
}

func TestPlanLabel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		planTier string
		want     string
	}{
		{name: "Google AI Pro", planTier: "Google AI Pro", want: "Pro"},
		{name: "Google AI Ultra", planTier: "Google AI Ultra", want: "Ultra"},
		{name: "Google AI Plus", planTier: "Google AI Plus", want: "Plus"},
		{name: "already short Pro", planTier: "Pro", want: "Pro"},
		{name: "Free", planTier: "Free", want: "Free"},
		{name: "Team Standard", planTier: "Team Standard", want: "Team Standard"},
		{name: "Gemini Enterprise", planTier: "Gemini Enterprise", want: "Gemini Enterprise"},
		{name: "empty", planTier: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := (Data{PlanTier: tt.planTier}).PlanLabel()
			if got != tt.want {
				t.Errorf("PlanLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestModelName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		model      *Model
		showEffort bool
		want       string
	}{
		{
			name:       "nil model",
			model:      nil,
			showEffort: false,
			want:       "",
		},
		{
			name:       "strips trailing effort by default",
			model:      &Model{ID: "gemini-4-neon-high", DisplayName: "Gemini Neon (High)", Effort: "high"},
			showEffort: false,
			want:       "Gemini Neon",
		},
		{
			name:       "shows lowercase effort when enabled",
			model:      &Model{ID: "gemini-4-neon-xhigh", DisplayName: "Gemini Neon (XHigh)", Effort: "xhigh"},
			showEffort: true,
			want:       "Gemini Neon (xhigh)",
		},
		{
			name:       "appends effort if not already in display_name",
			model:      &Model{ID: "gemini-4-neon-medium", DisplayName: "Gemini Neon", Effort: "medium"},
			showEffort: true,
			want:       "Gemini Neon (medium)",
		},
		{
			name:       "preserves orchestrator variant without effort",
			model:      &Model{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
			showEffort: false,
			want:       "Orchestrator (Neon)",
		},
		{
			name:       "preserves orchestrator variant with showEffort true",
			model:      &Model{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
			showEffort: true,
			want:       "Orchestrator (Neon)",
		},
		{
			name:       "third-party Claude model strips effort",
			model:      &Model{ID: "claude-opus-5-5-high", DisplayName: "Claude Opus 5.5 (High)", Effort: "high"},
			showEffort: false,
			want:       "Claude Opus 5.5",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := (Data{Model: tt.model}).ModelName(tt.showEffort)
			if got != tt.want {
				t.Errorf("ModelName(%v) = %q, want %q", tt.showEffort, got, tt.want)
			}
		})
	}
}

func TestActiveQuota(t *testing.T) {
	t.Parallel()

	f := func(v float64) *float64 { return &v }
	allQuota := map[string]QuotaBucket{
		"gemini-5h":     {RemainingFraction: f(0.5), ResetTime: "2026-12-29T14:28:15Z"},
		"gemini-weekly": {RemainingFraction: f(0.86), ResetTime: "2027-01-05T09:28:15Z"},
		"3p-5h":         {RemainingFraction: f(0.88), ResetTime: "2026-12-29T16:47:04Z"},
		"3p-weekly":     {RemainingFraction: f(0.94), ResetTime: "2027-01-05T11:47:04Z"},
	}

	tests := []struct {
		name       string
		data       Data
		want5h     *float64
		wantWeekly *float64
	}{
		{
			name: "Gemini Neon selects gemini group",
			data: Data{
				Model: &Model{ID: "gemini-4-neon-high"},
				Quota: allQuota,
			},
			want5h:     f(50),
			wantWeekly: f(14),
		},
		{
			name: "Orchestrator selects gemini group",
			data: Data{
				Model: &Model{ID: "gemini-pro-orchestrator-neon"},
				Quota: allQuota,
			},
			want5h:     f(50),
			wantWeekly: f(14),
		},
		{
			name: "Claude Opus selects 3p group",
			data: Data{
				Model: &Model{ID: "claude-opus-5-5-high"},
				Quota: allQuota,
			},
			want5h:     f(12),
			wantWeekly: f(6),
		},
		{
			name: "disabled bucket is omitted",
			data: Data{
				Model: &Model{ID: "gemini-4-neon-high"},
				Quota: map[string]QuotaBucket{
					"gemini-5h":     {RemainingFraction: f(0.5), Disabled: true},
					"gemini-weekly": {RemainingFraction: f(0.8)},
				},
			},
			want5h:     nil,
			wantWeekly: f(20),
		},
		{
			name: "credit-only bucket without remaining_fraction is omitted",
			data: Data{
				Model: &Model{ID: "gemini-4-neon-high"},
				Quota: map[string]QuotaBucket{
					"gemini-5h": {RemainingAmount: f(500)},
				},
			},
			want5h:     nil,
			wantWeekly: nil,
		},
		{
			name: "nil model returns nil buckets",
			data: Data{
				Model: nil,
				Quota: allQuota,
			},
			want5h:     nil,
			wantWeekly: nil,
		},
		{
			name: "empty quota returns nil buckets",
			data: Data{
				Model: &Model{ID: "gemini-4-neon-high"},
			},
			want5h:     nil,
			wantWeekly: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got5h, gotWeekly := tt.data.ActiveQuota()
			assertUsedPct(t, "5h", got5h, tt.want5h)
			assertUsedPct(t, "weekly", gotWeekly, tt.wantWeekly)
		})
	}
}

func assertUsedPct(t *testing.T, label string, bucket *QuotaBucket, want *float64) {
	t.Helper()
	if want == nil {
		if bucket != nil {
			t.Errorf("%s: got %+v, want nil", label, bucket)
		}
		return
	}
	if bucket == nil {
		t.Fatalf("%s: got nil, want used=%v", label, *want)
	}
	got := bucket.UsedPercentage()
	if got == nil {
		t.Fatalf("%s: UsedPercentage() = nil, want %v", label, *want)
	}
	if math.Abs(*got-*want) > 1e-9 {
		t.Errorf("%s: UsedPercentage() = %v, want %v", label, *got, *want)
	}
}

func TestContextPct(t *testing.T) {
	t.Parallel()

	pct := func(v float64) *float64 { return &v }
	readTestdata := func(t *testing.T, name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	tests := []struct {
		name  string
		input string
		want  *float64
	}{
		{
			name:  "no usage yet",
			input: `{"context_window":{"context_window_size":1048576}}`,
			want:  nil,
		},
		{
			name:  "no context window size",
			input: `{"context_window":{"total_input_tokens":56000,"used_percentage":14}}`,
			want:  nil,
		},
		{
			name: "1M window with 512k compact ceiling at 200k tokens",
			input: `{"context_window":{"context_window_size":1048576,` +
				`"total_input_tokens":209715,"used_percentage":40.96}}`,
			want: pct(209715.0 / 1048576.0 * 100),
		},
		{
			name:  "stdin_pro_helium fixture",
			input: readTestdata(t, "stdin_pro_helium.json"),
			want:  pct(22136.0 / 1048576.0 * 100),
		},
		{
			name:  "stdin_pro_neon_fresh fixture",
			input: readTestdata(t, "stdin_pro_neon_fresh.json"),
			want:  pct(0),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := Parse([]byte(tt.input))
			if err != nil {
				t.Fatal(err)
			}

			got := data.ContextPct()
			if (got == nil) != (tt.want == nil) || (got != nil && math.Abs(*got-*tt.want) > 1e-9) {
				t.Errorf("ContextPct() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompactWindow(t *testing.T) {
	t.Parallel()

	readTestdata := func(t *testing.T, name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	tests := []struct {
		name  string
		input string
		want  int
	}{
		{
			name:  "no usage yet",
			input: `{"context_window":{"context_window_size":1048576}}`,
			want:  0,
		},
		{
			name: "used_percentage of the full window",
			input: `{"context_window":{"context_window_size":1048576,` +
				`"total_input_tokens":262144,"used_percentage":25}}`,
			want: 1048576,
		},
		{
			name: "used_percentage of the 512k auto-compact window",
			input: `{"context_window":{"context_window_size":1048576,` +
				`"total_input_tokens":124246,"used_percentage":24.266796875}}`,
			want: 512000,
		},
		{
			name: "rounded used_percentage caps at the full window",
			input: `{"context_window":{"context_window_size":1048576,` +
				`"total_input_tokens":270000,"used_percentage":25}}`,
			want: 1048576,
		},
		{
			name:  "no context window size",
			input: `{"context_window":{"total_input_tokens":124246,"used_percentage":24.266796875}}`,
			want:  0,
		},
		{
			name: "zero used_percentage",
			input: `{"context_window":{"context_window_size":1048576,` +
				`"total_input_tokens":4000,"used_percentage":0}}`,
			want: 0,
		},
		{
			name:  "stdin_pro_helium fixture",
			input: readTestdata(t, "stdin_pro_helium.json"),
			want:  512000,
		},
		{
			name:  "stdin_pro_neon_fresh fixture",
			input: readTestdata(t, "stdin_pro_neon_fresh.json"),
			want:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := Parse([]byte(tt.input))
			if err != nil {
				t.Fatal(err)
			}

			got := data.CompactWindow()
			if got != tt.want {
				t.Errorf("CompactWindow() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestCacheMiss(t *testing.T) {
	t.Parallel()

	readTestdata := func(t *testing.T, name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{
			name:  "nil current_usage",
			input: `{"context_window":{"current_usage":null}}`,
			want:  false,
		},
		{
			name:  "zero input tokens",
			input: `{"context_window":{"current_usage":{"input_tokens":0,"cache_read_input_tokens":0}}}`,
			want:  false,
		},
		{
			name:  "cold request with zero cache read",
			input: `{"context_window":{"current_usage":{"input_tokens":500,"cache_read_input_tokens":0}}}`,
			want:  true,
		},
		{
			name: "cache creation tokens count toward total",
			input: `{"context_window":{"current_usage":{"input_tokens":0,` +
				`"cache_creation_input_tokens":1000,"cache_read_input_tokens":0}}}`,
			want: true,
		},
		{
			name:  "warm cache hit",
			input: `{"context_window":{"current_usage":{"input_tokens":2124,"cache_read_input_tokens":61119}}}`,
			want:  false,
		},
		{
			name:  "stdin_pro_helium fixture is cold",
			input: readTestdata(t, "stdin_pro_helium.json"),
			want:  true,
		},
		{
			name:  "stdin_pro_neon_fresh fixture has nil current_usage",
			input: readTestdata(t, "stdin_pro_neon_fresh.json"),
			want:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := Parse([]byte(tt.input))
			if err != nil {
				t.Fatal(err)
			}

			got := data.CacheMiss()
			if got != tt.want {
				t.Errorf("CacheMiss() = %v, want %v", got, tt.want)
			}
		})
	}
}
