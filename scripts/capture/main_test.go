package main

import (
	"testing"
)

func TestPlanSlug(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		planTier string
		want     string
	}{
		{name: "Google AI Pro", planTier: "Google AI Pro", want: "pro"},
		{name: "Google AI Ultra", planTier: "Google AI Ultra", want: "ultra"},
		{name: "Team Standard", planTier: "Team Standard", want: "team_standard"},
		{name: "Gemini Enterprise", planTier: "Gemini Enterprise", want: "gemini_enterprise"},
		{name: "empty", planTier: "", want: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := planSlug(tt.planTier); got != tt.want {
				t.Errorf("planSlug(%q) = %q, want %q", tt.planTier, got, tt.want)
			}
		})
	}
}

func TestModelSlug(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   string
		want string
	}{
		{name: "Gemini Neon", id: "gemini-4-neon-high", want: "neon"},
		{name: "Gemini Helium", id: "gemini-helium-low", want: "helium"},
		{name: "Orchestrator Neon", id: "gemini-pro-orchestrator-neon", want: "orchestrator_neon"},
		{name: "Orchestrator generic", id: "gemini-orchestrator", want: "orchestrator"},
		{name: "Claude Opus", id: "claude-opus-5-5-high", want: "opus"},
		{name: "unknown model", id: "custom-model-v2", want: "custom_model_v2"},
		{name: "empty", id: "", want: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := modelSlug(tt.id); got != tt.want {
				t.Errorf("modelSlug(%q) = %q, want %q", tt.id, got, tt.want)
			}
		})
	}
}

func TestSanitizePayload(t *testing.T) {
	t.Parallel()

	t.Run("sanitizes populated fields", func(t *testing.T) {
		t.Parallel()

		m := map[string]any{
			"cwd":                "/home/fredrik/code/secret",
			"session_id":         "real-session-123",
			"conversation_id":    "real-conv-456",
			"conversation_title": "Private topic",
			"email":              "real@example.org",
			"transcript_path":    "/home/fredrik/.gemini/antigravity-cli/brain/real/transcript.jsonl",
			"workspace": map[string]any{
				"current_dir": "/home/fredrik/code/secret",
				"project_dir": "/home/fredrik/code/secret",
			},
			"vcs": map[string]any{
				"type":   "git",
				"branch": "feat/secret-feature",
			},
			"agent": map[string]any{
				"name": "Internal Reviewer",
			},
			"subagents": []any{
				map[string]any{
					"name":   "Billing Debugger",
					"role":   "Database Debugger",
					"status": "running",
				},
			},
			"cost": map[string]any{
				"total_usd":    4.56,
				"subagent_usd": 1.23,
				"estimated":    true,
			},
			"plan_tier": "Google AI Pro",
		}

		sanitizePayload(m)

		if m["cwd"] != "/sanitized/project" {
			t.Errorf("cwd = %v, want /sanitized/project", m["cwd"])
		}
		if m["email"] != "sanitized-email" {
			t.Errorf("email = %v, want sanitized-email", m["email"])
		}
		if m["session_id"] != "sanitized-session-id" {
			t.Errorf("session_id = %v, want sanitized-session-id", m["session_id"])
		}
		if m["conversation_id"] != "sanitized-conversation-id" {
			t.Errorf("conversation_id = %v, want sanitized-conversation-id", m["conversation_id"])
		}
		if m["conversation_title"] != "sanitized-conversation-title" {
			t.Errorf("conversation_title = %v, want sanitized-conversation-title", m["conversation_title"])
		}
		if m["transcript_path"] != "/sanitized/transcript.jsonl" {
			t.Errorf("transcript_path = %v, want /sanitized/transcript.jsonl", m["transcript_path"])
		}
		ws := m["workspace"].(map[string]any)
		if ws["current_dir"] != "/sanitized/project" || ws["project_dir"] != "/sanitized/project" {
			t.Errorf("workspace = %+v", ws)
		}
		vcs := m["vcs"].(map[string]any)
		if vcs["branch"] != "main" {
			t.Errorf("vcs.branch = %v, want main", vcs["branch"])
		}
		agent := m["agent"].(map[string]any)
		if agent["name"] != "sanitized-agent" {
			t.Errorf("agent.name = %v, want sanitized-agent", agent["name"])
		}
		sub := m["subagents"].([]any)[0].(map[string]any)
		if sub["name"] != "sanitized-subagent" || sub["role"] != "sanitized-role" || sub["status"] != "running" {
			t.Errorf("subagents[0] = %+v", sub)
		}
		cost := m["cost"].(map[string]any)
		if cost["total_usd"] != 0 || cost["subagent_usd"] != 0 {
			t.Errorf("cost = %+v", cost)
		}
		if m["plan_tier"] != "Google AI Pro" {
			t.Errorf("plan_tier modified unexpectedly: %v", m["plan_tier"])
		}
	})

	t.Run("preserves empty strings", func(t *testing.T) {
		t.Parallel()

		m := map[string]any{
			"session_id":      "",
			"conversation_id": "",
		}

		sanitizePayload(m)

		if m["session_id"] != "" {
			t.Errorf("session_id = %v, want empty", m["session_id"])
		}
		if m["conversation_id"] != "" {
			t.Errorf("conversation_id = %v, want empty", m["conversation_id"])
		}
	})
}

func TestPickIncident(t *testing.T) {
	t.Parallel()

	incidents := []map[string]any{
		{
			"id":                "unrelated",
			"service_key":       "other",
			"affected_products": []any{map[string]any{"id": "other"}},
		},
		{
			"id":                "gemini-hit",
			"service_key":       "zall",
			"affected_products": []any{map[string]any{"id": "Z0FZJAMvEB4j3NbCJs6B"}},
		},
	}

	got := pickIncident(incidents, cloudProductIDs)
	if got["id"] != "gemini-hit" {
		t.Errorf("pickIncident() id = %v, want gemini-hit", got["id"])
	}

	fallback := pickIncident(incidents[:1], cloudProductIDs)
	if fallback["id"] != "unrelated" {
		t.Errorf("pickIncident() fallback id = %v, want unrelated", fallback["id"])
	}

	if empty := pickIncident(nil, cloudProductIDs); empty != nil {
		t.Errorf("pickIncident(nil) = %v, want nil", empty)
	}
}
