package render

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fredrikaverpil/agyline/internal/pr"
	"github.com/fredrikaverpil/agyline/internal/status"
	"github.com/fredrikaverpil/agyline/internal/stdin"
	"github.com/fredrikaverpil/agyline/internal/update"
)

func TestContextColorFunc(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		warnPct int
		pct     int
		want    string
	}{
		{name: "smart zone 0%", warnPct: 80, pct: 0, want: Green},
		{name: "smart zone 40%", warnPct: 80, pct: 40, want: Green},
		{name: "dumb zone 41%", warnPct: 80, pct: 41, want: Yellow},
		{name: "dumb zone 60%", warnPct: 80, pct: 60, want: Yellow},
		{name: "danger zone 61%", warnPct: 80, pct: 61, want: Orange},
		{name: "danger zone 79%", warnPct: 80, pct: 79, want: Orange},
		{name: "near compaction 80%", warnPct: 80, pct: 80, want: Red},
		{name: "near compaction 100%", warnPct: 80, pct: 100, want: Red},
		{name: "below custom warnPct 38%", warnPct: 39, pct: 38, want: Green},
		{name: "at custom warnPct 39% overrides green", warnPct: 39, pct: 39, want: Red},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := ContextColorFunc(tt.warnPct)(tt.pct)
			if got != tt.want {
				t.Errorf("ContextColorFunc(%d)(%d) = %q, want %q", tt.warnPct, tt.pct, got, tt.want)
			}
		})
	}
}

func TestContextWarnPct(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		compactWindow     int
		contextWindowSize int
		want              int
	}{
		{
			name:              "default full window",
			contextWindowSize: 1048576,
			want:              80,
		},
		{
			name:              "512k compact window on 1M",
			compactWindow:     512000,
			contextWindowSize: 1048576,
			want:              39,
		},
		{
			name:              "missing context window size warns at 80%",
			compactWindow:     512000,
			contextWindowSize: 0,
			want:              80,
		},
		{
			name:              "small compact window clamps to 1%",
			compactWindow:     1,
			contextWindowSize: 1048576,
			want:              1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := contextWarnPct(tt.compactWindow, tt.contextWindowSize)
			if got != tt.want {
				t.Errorf("contextWarnPct(%d, %d) = %d, want %d", tt.compactWindow, tt.contextWindowSize, got, tt.want)
			}
		})
	}
}

func TestQuotaColor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		pct  int
		want string
	}{
		{name: "0% blue", pct: 0, want: BrightBlue},
		{name: "74% blue", pct: 74, want: BrightBlue},
		{name: "75% magenta", pct: 75, want: BrightMagenta},
		{name: "89% magenta", pct: 89, want: BrightMagenta},
		{name: "90% red", pct: 90, want: Red},
		{name: "100% red", pct: 100, want: Red},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := QuotaColor(tt.pct)
			if got != tt.want {
				t.Errorf("QuotaColor(%d) = %q, want %q", tt.pct, got, tt.want)
			}
		})
	}
}

func TestBar(t *testing.T) {
	t.Parallel()

	colorFn := func(int) string { return BrightBlue }

	tests := []struct {
		name      string
		pct       int
		wantFull  int
		wantEmpty int
		wantPct   int
	}{
		{name: "0%", pct: 0, wantFull: 0, wantEmpty: 5, wantPct: 0},
		{name: "20% boundary", pct: 20, wantFull: 1, wantEmpty: 4, wantPct: 20},
		{name: "50%", pct: 50, wantFull: 2, wantEmpty: 3, wantPct: 50},
		{name: "100%", pct: 100, wantFull: 5, wantEmpty: 0, wantPct: 100},
		{name: "negative clamped", pct: -5, wantFull: 0, wantEmpty: 5, wantPct: 0},
		{name: "over 100 clamped", pct: 120, wantFull: 5, wantEmpty: 0, wantPct: 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Bar(tt.pct, colorFn)
			if full := strings.Count(got, "█"); full != tt.wantFull {
				t.Errorf("Bar(%d) filled blocks = %d, want %d", tt.pct, full, tt.wantFull)
			}
			if empty := strings.Count(got, "░"); empty != tt.wantEmpty {
				t.Errorf("Bar(%d) empty blocks = %d, want %d", tt.pct, empty, tt.wantEmpty)
			}
			wantPct := fmt.Sprintf("%d%%", tt.wantPct)
			if !strings.Contains(got, wantPct) {
				t.Errorf("Bar(%d) = %q, missing %q", tt.pct, got, wantPct)
			}
		})
	}
}

func TestIdentity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		planLabel string
		model     string
		want      string
	}{
		{
			name:      "plan and model",
			planLabel: "Pro",
			model:     "Gemini Neon",
			want:      Cyan + "Pro" + Reset + Dim + " │ " + Reset + Cyan + "Gemini Neon" + Reset,
		},
		{name: "model only", planLabel: "", model: "Gemini Helium", want: Cyan + "Gemini Helium" + Reset},
		{name: "both empty", planLabel: "", model: "", want: ""},
		{name: "plan only returns empty", planLabel: "Pro", model: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Identity(tt.planLabel, tt.model)
			if got != tt.want {
				t.Errorf("Identity(%q, %q) = %q, want %q", tt.planLabel, tt.model, got, tt.want)
			}
		})
	}
}

func TestMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		mode string
		want string
	}{
		{name: "empty defaults to manual", mode: "", want: Dim + "⏸ manual" + Reset},
		{name: "whitespace defaults to manual", mode: "   ", want: Dim + "⏸ manual" + Reset},
		{name: "default mode", mode: "default", want: Dim + "⏸ manual" + Reset},
		{name: "manual mode", mode: "manual", want: Dim + "⏸ manual" + Reset},
		{name: "auto", mode: "auto", want: Yellow + "▸▸ auto" + Reset},
		{name: "accept-edits", mode: "accept-edits", want: BrightMagenta + "▸▸ accept-edits" + Reset},
		{name: "plan", mode: "plan", want: Green + "⏸ plan" + Reset},
		{name: "unknown falls back to yellow", mode: "custom", want: Yellow + "▸▸ custom" + Reset},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Mode(tt.mode)
			if got != tt.want {
				t.Errorf("Mode(%q) = %q, want %q", tt.mode, got, tt.want)
			}
		})
	}
}

func TestOutput(t *testing.T) {
	t.Parallel()

	sep := Dim + " │ " + Reset
	ident := Identity("Pro", "Gemini Neon")

	tests := []struct {
		name            string
		identity        string
		contextBar      string
		quota5h         string
		quotaWeekly     string
		cost            string
		statusIndicator string
		updateIndicator string
		want            string
	}{
		{
			name:       "identity and context only",
			identity:   ident,
			contextBar: "█░░░░ 23%",
			want:       ident + sep + "█░░░░ 23%",
		},
		{
			name:       "empty identity omits leading separator",
			identity:   "",
			contextBar: "░░░░░ 0%",
			want:       "░░░░░ 0%",
		},
		{
			name:            "all segments",
			identity:        ident,
			contextBar:      "██░░░ 42%",
			quota5h:         "███░░ 62% (15:00)",
			quotaWeekly:     "█░░░░ 27% (Mon 09:00)",
			cost:            "$0.42",
			statusIndicator: Orange + "🔥▄▂" + Reset,
			updateIndicator: Green + "↑" + Reset,
			want: ident + sep + "██░░░ 42%" + sep + "███░░ 62% (15:00)" + sep +
				"█░░░░ 27% (Mon 09:00)" + sep + "$0.42" + sep +
				Orange + "🔥▄▂" + Reset + sep + Green + "↑" + Reset,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Output(
				tt.identity,
				tt.contextBar,
				tt.quota5h,
				tt.quotaWeekly,
				tt.cost,
				tt.statusIndicator,
				tt.updateIndicator,
			)
			if got != tt.want {
				t.Errorf("Output() =\n  %q\nwant\n  %q", got, tt.want)
			}
		})
	}
}

func TestResetTime(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.Local)
	sameDay := now.Add(2 * time.Hour)
	diffDay := now.Add(48 * time.Hour)

	tests := []struct {
		name string
		iso  string
		want string
	}{
		{name: "empty", iso: "", want: ""},
		{name: "invalid", iso: "not-a-timestamp", want: ""},
		{name: "same day", iso: sameDay.Format(time.RFC3339), want: sameDay.Format("15:04")},
		{name: "different day", iso: diffDay.Format(time.RFC3339), want: diffDay.Format("Mon 15:04")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := ResetTime(tt.iso, now)
			if got != tt.want {
				t.Errorf("ResetTime(%q) = %q, want %q", tt.iso, got, tt.want)
			}
		})
	}
}

func TestStatusIndicator(t *testing.T) {
	t.Parallel()

	const cloudURL = "https://status.cloud.google.com"
	const workspaceURL = "https://www.google.com/appsstatus/dashboard/"

	tests := []struct {
		name      string
		indicator string
		url       string
		want      string
	}{
		{name: "none", indicator: "none", url: cloudURL, want: ""},
		{name: "empty", indicator: "", url: cloudURL, want: ""},
		{name: "unknown", indicator: "maintenance", url: cloudURL, want: ""},
		{
			name:      "minor with Cloud URL",
			indicator: "minor",
			url:       cloudURL,
			want:      "\033]8;;" + cloudURL + "\a" + Orange + "🔥▂" + Reset + "\033]8;;\a",
		},
		{
			name:      "major with Workspace URL",
			indicator: "major",
			url:       workspaceURL,
			want:      "\033]8;;" + workspaceURL + "\a" + Orange + "🔥▄▂" + Reset + "\033]8;;\a",
		},
		{
			name:      "critical without URL",
			indicator: "critical",
			url:       "",
			want:      Orange + "🔥▆▄▂" + Reset,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := StatusIndicator(tt.indicator, tt.url)
			if got != tt.want {
				t.Errorf("StatusIndicator(%q, %q) = %q, want %q", tt.indicator, tt.url, got, tt.want)
			}
		})
	}
}

func TestUpdateIndicator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tag  string
		want string
	}{
		{name: "empty", tag: "", want: ""},
		{
			name: "version tag",
			tag:  "v0.2.0",
			want: "\033]8;;https://github.com/fredrikaverpil/agyline/releases/tag/v0.2.0\a" +
				Green + "↑" + Reset + "\033]8;;\a",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := UpdateIndicator(tt.tag)
			if got != tt.want {
				t.Errorf("UpdateIndicator(%q) = %q, want %q", tt.tag, got, tt.want)
			}
		})
	}
}

func TestPRIndicator(t *testing.T) {
	t.Parallel()

	const prURL = "https://github.com/fredrikaverpil/agyline/pull/41"

	tests := []struct {
		name string
		in   *pr.Response
		want string
	}{
		{name: "nil", in: nil, want: ""},
		{name: "zero number", in: &pr.Response{Number: 0}, want: ""},
		{
			name: "pending with URL",
			in:   &pr.Response{Number: 41, URL: prURL, Status: pr.StatusPending},
			want: Dim + "PR" + Reset + " \033]8;;" + prURL + "\a" + Yellow + Underline + "#41" + Reset + "\033]8;;\a",
		},
		{
			name: "ready",
			in:   &pr.Response{Number: 12, URL: prURL, Status: pr.StatusReady},
			want: Dim + "PR" + Reset + " \033]8;;" + prURL + "\a" + Green + Underline + "#12" + Reset + "\033]8;;\a",
		},
		{
			name: "failing",
			in:   &pr.Response{Number: 7, URL: prURL, Status: pr.StatusFailing},
			want: Dim + "PR" + Reset + " \033]8;;" + prURL + "\a" + Red + Underline + "#7" + Reset + "\033]8;;\a",
		},
		{
			name: "merged",
			in:   &pr.Response{Number: 9, URL: prURL, Status: pr.StatusMerged},
			want: Dim + "PR" + Reset + " \033]8;;" + prURL + "\a" + Magenta + Underline + "#9" + Reset + "\033]8;;\a",
		},
		{
			name: "closed",
			in:   &pr.Response{Number: 6, URL: prURL, Status: pr.StatusClosed},
			want: Dim + "PR" + Reset + " \033]8;;" + prURL + "\a" + Dim + Underline + "#6" + Reset + "\033]8;;\a",
		},
		{
			name: "draft without URL",
			in:   &pr.Response{Number: 5, Status: pr.StatusDraft},
			want: Dim + "PR" + Reset + " " + Dim + Underline + "#5" + Reset,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := PRIndicator(tt.in)
			if got != tt.want {
				t.Errorf("PRIndicator(%+v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestCost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		usd  float64
		want string
	}{
		{name: "zero", usd: 0, want: "$0.00"},
		{name: "small", usd: 0.05, want: "$0.05"},
		{name: "typical", usd: 1.23, want: "$1.23"},
		{name: "large", usd: 42.5, want: "$42.50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Cost(tt.usd)
			if got != tt.want {
				t.Errorf("Cost(%v) = %q, want %q", tt.usd, got, tt.want)
			}
		})
	}
}

func TestCwdName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		cwd    string
		maxLen int
		want   string
	}{
		{name: "unix path", cwd: "/home/user/code/agyline", maxLen: 30, want: "agyline"},
		{name: "windows path", cwd: `C:\Users\dev\agyline`, maxLen: 30, want: "agyline"},
		{name: "root slash", cwd: "/", maxLen: 30, want: ""},
		{name: "windows drive root", cwd: `C:\`, maxLen: 30, want: ""},
		{name: "empty", cwd: "", maxLen: 30, want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := cwdName(tt.cwd, tt.maxLen)
			if got != tt.want {
				t.Errorf("cwdName(%q, %d) = %q, want %q", tt.cwd, tt.maxLen, got, tt.want)
			}
		})
	}
}

func TestCompactName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{name: "short unchanged", input: "main", maxLen: 30, want: "main"},
		{name: "at limit", input: strings.Repeat("a", 30), maxLen: 30, want: strings.Repeat("a", 30)},
		{name: "truncated", input: "feat/very-long-branch-name-for-testing", maxLen: 20, want: "feat/very…or-testing"},
		{name: "unicode", input: "日本語テスト文字列", maxLen: 5, want: "日本…字列"},
		{name: "maxLen 1", input: "abcdef", maxLen: 1, want: "…"},
		{name: "maxLen 0 disables truncation", input: "abcdef", maxLen: 0, want: "abcdef"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := compactName(tt.input, tt.maxLen)
			if got != tt.want {
				t.Errorf("compactName(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.want)
			}
		})
	}
}

func TestTruncateTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{name: "empty", input: "", maxLen: 40, want: ""},
		{name: "whitespace only", input: " \t\n ", maxLen: 40, want: ""},
		{name: "short unchanged", input: "my-session-title", maxLen: 40, want: "my-session-title"},
		{name: "collapses newlines and spaces", input: "  fix\n  status\tline  ", maxLen: 40, want: "fix status line"},
		{name: "at limit", input: strings.Repeat("a", 40), maxLen: 40, want: strings.Repeat("a", 40)},
		{
			name:   "truncated at end",
			input:  "Implement optional conversation title rendering",
			maxLen: 20,
			want:   "Implement optional…",
		},
		{
			name:   "truncated mid-word",
			input:  "my-very-long-session-title-name",
			maxLen: 15,
			want:   "my-very-long-s…",
		},
		{name: "unicode", input: "日本語テスト文字列", maxLen: 5, want: "日本語テ…"},
		{name: "maxLen 1", input: "abcdef", maxLen: 1, want: "…"},
		{name: "maxLen 0 disables truncation", input: "abcdef", maxLen: 0, want: "abcdef"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := truncateTitle(tt.input, tt.maxLen)
			if got != tt.want {
				t.Errorf("truncateTitle(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.want)
			}
		})
	}
}

func TestBuild(t *testing.T) {
	t.Parallel()

	f := func(v float64) *float64 { return &v }
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.Local)
	sameDayReset := now.Add(3 * time.Hour)
	weeklyReset := now.Add(72 * time.Hour)

	tests := []struct {
		name       string
		params     Params
		wantSubstr []string
		omitSubstr []string
	}{
		{
			name: "typical Pro session with quotas",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Neon",
				Mode:           "auto",
				ContextUsedPct: f(23.4),
				Quota5h: &stdin.QuotaBucket{
					RemainingFraction: f(0.5),
					ResetTime:         sameDayReset.Format(time.RFC3339),
				},
				QuotaWeekly: &stdin.QuotaBucket{
					RemainingFraction: f(0.86),
					ResetTime:         weeklyReset.Format(time.RFC3339),
				},
			},
			wantSubstr: []string{
				"Pro │ Gemini Neon │ █░░░░ 23%",
				"██░░░ 50% (" + sameDayReset.Format("15:04") + ")",
				"░░░░░ 14% (" + weeklyReset.Format("Mon 15:04") + ")",
				"\n▸▸ auto",
			},
			omitSubstr: []string{"⚠️", "🥵", "🥊", "🔥", "↑", "$"},
		},
		{
			name: "context warnings and indicators",
			params: Params{
				PlanLabel:         "Gemini Enterprise",
				Model:             "Gemini Neon (high)",
				ContextUsedPct:    f(82.0),
				Exceeds200kTokens: true,
				CacheMiss:         true,
				ShowCost:          true,
				CostUSD:           1.45,
				ShowCwd:           true,
				Cwd:               "/home/user/agyline",
				CwdMaxLen:         30,
				ShowBranch:        true,
				Branch:            "main",
				BranchMaxLen:      30,
				Status:            &status.Response{Indicator: "major", URL: "https://status.cloud.google.com"},
				Update:            &update.Response{TagName: "v0.1.0"},
			},
			wantSubstr: []string{
				"Gemini Enterprise",
				"Gemini Neon (high)",
				"agyline",
				"main",
				"82% ⚠️ 🥵 🥊",
				"$1.45",
				"🔥▄▂",
				"https://status.cloud.google.com",
				"↑",
				"https://github.com/fredrikaverpil/agyline/releases/tag/v0.1.0",
			},
		},
		{
			name: "cost hidden when zero even with ShowCost true",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Helium",
				ContextUsedPct: f(0),
				ShowCost:       true,
				CostUSD:        0,
			},
			wantSubstr: []string{"░░░░░ 0%", "\n⏸ manual"},
			omitSubstr: []string{"$"},
		},
		{
			name: "conversation title shown on line 2 when enabled",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Neon",
				Mode:           "auto",
				ContextUsedPct: f(10),
				ShowTitle:      true,
				Title:          "my-session-title",
				TitleMaxLen:    40,
			},
			wantSubstr: []string{"\n▸▸ auto │ my-session-title"},
		},
		{
			name: "conversation title truncated on line 2",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Neon",
				Mode:           "plan",
				ContextUsedPct: f(10),
				ShowTitle:      true,
				Title:          "Implement optional conversation title rendering",
				TitleMaxLen:    20,
			},
			wantSubstr: []string{"\n⏸ plan │ Implement optional…"},
		},
		{
			name: "conversation title omitted when empty or disabled",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Neon",
				Mode:           "accept-edits",
				ContextUsedPct: f(10),
				ShowTitle:      false,
				Title:          "should-not-appear",
				TitleMaxLen:    40,
			},
			wantSubstr: []string{"\n▸▸ accept-edits"},
			omitSubstr: []string{"should-not-appear", "accept-edits │"},
		},
		{
			name: "empty conversation title with ShowTitle true omits separator",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Neon",
				Mode:           "auto",
				ContextUsedPct: f(10),
				ShowTitle:      true,
				Title:          "   ",
				TitleMaxLen:    40,
			},
			wantSubstr: []string{"\n▸▸ auto"},
			omitSubstr: []string{"auto │"},
		},
		{
			name: "near 512k compaction on 1M window",
			params: Params{
				PlanLabel:         "Pro",
				Model:             "Gemini Neon",
				ContextUsedPct:    f(39.0),
				ContextWindowSize: 1048576,
				CompactWindow:     512000,
				Exceeds200kTokens: true,
			},
			wantSubstr: []string{Red + "█", "39% ⚠️ 🥵"},
		},
		{
			name: "cold prompt cache shows boxing glove",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Helium",
				ContextUsedPct: f(2.1),
				CacheMiss:      true,
			},
			wantSubstr: []string{"░░░░░ 2% 🥊"},
			omitSubstr: []string{"⚠️", "🥵"},
		},
		{
			name: "open PR shown on line 2 with vertical divider",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Neon",
				Mode:           "accept-edits",
				ContextUsedPct: f(10),
				PR: &pr.Response{
					Number: 41,
					URL:    "https://github.com/fredrikaverpil/agyline/pull/41",
					Status: pr.StatusPending,
				},
			},
			wantSubstr: []string{
				"\n▸▸ accept-edits │ PR #41",
				"https://github.com/fredrikaverpil/agyline/pull/41",
			},
		},
		{
			name: "open PR and title both shown on line 2",
			params: Params{
				PlanLabel:      "Pro",
				Model:          "Gemini Neon",
				Mode:           "auto",
				ContextUsedPct: f(10),
				PR: &pr.Response{
					Number: 41,
					URL:    "https://github.com/fredrikaverpil/agyline/pull/41",
					Status: pr.StatusReady,
				},
				ShowTitle:   true,
				Title:       "my-session-title",
				TitleMaxLen: 40,
			},
			wantSubstr: []string{"\n▸▸ auto │ my-session-title │ PR #41"},
		},
	}

	ansiRe := regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\a]*\a`)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := buildAt(tt.params, now)
			if !strings.HasPrefix(got, Reset) {
				t.Errorf("buildAt() missing leading Reset prefix")
			}
			if strings.Contains(got, " ") {
				t.Errorf("buildAt() contains regular spaces instead of NBSP: %q", got)
			}

			normalized := strings.ReplaceAll(got, "\u00A0", " ")
			plain := ansiRe.ReplaceAllString(normalized, "")
			for _, want := range tt.wantSubstr {
				if !strings.Contains(plain, want) && !strings.Contains(normalized, want) {
					t.Errorf("buildAt() missing %q in:\n  plain: %q\n  raw:   %q", want, plain, normalized)
				}
			}
			for _, omit := range tt.omitSubstr {
				if strings.Contains(plain, omit) {
					t.Errorf("buildAt() unexpectedly contains %q in:\n  %q", omit, plain)
				}
			}
		})
	}
}
