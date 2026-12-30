// Package render formats the agyline ANSI status line.
package render

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/fredrikaverpil/agyline/internal/pr"
	"github.com/fredrikaverpil/agyline/internal/status"
	"github.com/fredrikaverpil/agyline/internal/stdin"
	"github.com/fredrikaverpil/agyline/internal/update"
)

// ANSI color constants.
const (
	Green         = "\033[32m"
	Yellow        = "\033[33m"
	Red           = "\033[31m"
	Magenta       = "\033[35m"
	Cyan          = "\033[36m"
	BrightBlue    = "\033[94m"
	BrightMagenta = "\033[95m"
	Orange        = "\033[38;5;208m"
	Dim           = "\033[2m"
	Underline     = "\033[4m"
	Reset         = "\033[0m"
)

const barWidth = 5

// Params holds all data needed to build the status line.
type Params struct {
	PlanLabel         string
	Model             string
	Mode              string
	ContextUsedPct    *float64
	ContextWindowSize int
	CompactWindow     int
	Exceeds200kTokens bool
	CacheMiss         bool
	Quota5h           *stdin.QuotaBucket
	QuotaWeekly       *stdin.QuotaBucket
	Status            *status.Response
	Update            *update.Response
	PR                *pr.Response
	ShowCwd           bool
	Cwd               string
	CwdMaxLen         int
	ShowBranch        bool
	Branch            string
	BranchMaxLen      int
	ShowCost          bool
	CostUSD           float64
	ShowTitle         bool
	Title             string
	TitleMaxLen       int
}

// Build assembles the complete status line string from all collected data.
func Build(p Params) string {
	return buildAt(p, time.Now())
}

// buildAt assembles the status line relative to now for deterministic testing.
func buildAt(p Params, now time.Time) string {
	identity := Identity(p.PlanLabel, p.Model)

	contextPct := 0
	if p.ContextUsedPct != nil {
		contextPct = int(math.Round(*p.ContextUsedPct))
	}
	warnPct := contextWarnPct(p.CompactWindow, p.ContextWindowSize)
	contextBar := Bar(contextPct, ContextColorFunc(warnPct))
	if contextPct >= warnPct {
		contextBar += " ⚠️"
	}
	if p.Exceeds200kTokens {
		contextBar += " 🥵"
	}
	if p.CacheMiss {
		contextBar += " 🥊"
	}

	quota5h := quotaBar(p.Quota5h, now)
	quotaWeekly := quotaBar(p.QuotaWeekly, now)

	var statusStr string
	if p.Status != nil {
		statusStr = StatusIndicator(p.Status.Indicator, p.Status.URL)
	}

	var updateStr string
	if p.Update != nil {
		updateStr = UpdateIndicator(p.Update.TagName)
	}

	sep := Dim + " │ " + Reset
	identityFull := identity
	if p.ShowCwd {
		if name := cwdName(p.Cwd, p.CwdMaxLen); name != "" {
			identityFull = appendSegment(identityFull, Yellow+name+Reset, sep)
		}
	}
	if p.ShowBranch {
		if name := compactName(p.Branch, p.BranchMaxLen); name != "" {
			identityFull = appendSegment(identityFull, Magenta+name+Reset, sep)
		}
	}

	var costStr string
	if p.ShowCost && p.CostUSD > 0 {
		costStr = Cost(p.CostUSD)
	}

	out := Output(identityFull, contextBar, quota5h, quotaWeekly, costStr, statusStr, updateStr)
	line2 := Mode(p.Mode)
	if p.ShowTitle {
		if title := truncateTitle(p.Title, p.TitleMaxLen); title != "" {
			line2 = appendSegment(line2, Dim+title+Reset, sep)
		}
	}
	if prStr := PRIndicator(p.PR); prStr != "" {
		line2 = appendSegment(line2, prStr, sep)
	}
	if line2 != "" {
		out += "\n" + line2
	}
	// Leading reset clears stale ANSI state from previous renders.
	// Non-breaking spaces prevent the terminal from collapsing whitespace.
	return Reset + strings.ReplaceAll(out, " ", "\u00A0")
}

// quotaBar formats a single quota bucket with its optional reset timestamp.
func quotaBar(b *stdin.QuotaBucket, now time.Time) string {
	if b == nil {
		return ""
	}
	used := b.UsedPercentage()
	if used == nil {
		return ""
	}
	pct := int(math.Round(*used))
	s := Bar(pct, QuotaColor)
	if reset := ResetTime(b.ResetTime, now); reset != "" {
		s += " (" + reset + ")"
	}
	return s
}

// appendSegment joins segment onto base with sep when base is non-empty.
func appendSegment(base, segment, sep string) string {
	if base == "" {
		return segment
	}
	return base + sep + segment
}

// Bar renders a 5-character progress bar with ANSI colors.
func Bar(pct int, colorFn func(int) string) string {
	pct = max(0, min(100, pct))
	filled := pct * barWidth / 100
	empty := barWidth - filled
	color := colorFn(pct)

	return fmt.Sprintf(
		"%s%s%s%s%s %d%%",
		color, strings.Repeat("█", filled),
		Dim, strings.Repeat("░", empty),
		Reset, pct,
	)
}

// contextWarnPct returns the share of the context window at which to warn of auto-compaction:
// 80% of the auto-compact window, falling back to 80% when window sizes are unknown.
func contextWarnPct(compactWindow, contextWindowSize int) int {
	if contextWindowSize <= 0 {
		return 80
	}
	window := contextWindowSize
	if compactWindow > 0 {
		window = compactWindow
	}
	return max(1, window*80/contextWindowSize)
}

// ContextColorFunc returns a color function for context window usage zones:
//   - Smart (green): 0–40%
//   - Dumb (yellow): 41–60%
//   - Danger (orange): 61%–warnPct
//   - Near compaction (red): ≥warnPct (takes precedence over other zones)
func ContextColorFunc(warnPct int) func(int) string {
	return func(pct int) string {
		switch {
		case pct >= warnPct:
			return Red
		case pct > 60:
			return Orange
		case pct > 40:
			return Yellow
		default:
			return Green
		}
	}
}

// QuotaColor returns the ANSI color for a quota usage percentage.
func QuotaColor(pct int) string {
	switch {
	case pct >= 90:
		return Red
	case pct >= 75:
		return BrightMagenta
	default:
		return BrightBlue
	}
}

// Identity returns the "Plan │ Model" segment.
func Identity(planLabel, model string) string {
	switch {
	case model != "" && planLabel != "":
		return Cyan + planLabel + Reset + Dim + " │ " + Reset + Cyan + model + Reset
	case model != "":
		return Cyan + model + Reset
	default:
		return ""
	}
}

// Mode formats the agy cycle_mode (e.g. "auto", "accept-edits", "plan") as a
// dedicated second-line indicator with mode-specific ANSI color.
// Empty, "default", and "manual" render as dim manual mode so the status bar
// height stays stable when cycling modes.
func Mode(mode string) string {
	mode = strings.TrimSpace(mode)
	switch strings.ToLower(mode) {
	case "", "default", "manual":
		return Dim + "⏸ manual" + Reset
	case "auto":
		return Yellow + "▸▸ " + mode + Reset
	case "accept-edits":
		return BrightMagenta + "▸▸ " + mode + Reset
	case "plan":
		return Green + "⏸ " + mode + Reset
	default:
		return Yellow + "▸▸ " + mode + Reset
	}
}

// Output assembles all non-empty segments into a single-line status output.
func Output(identity, contextBar, quota5h, quotaWeekly, cost, statusIndicator, updateIndicator string) string {
	sep := Dim + " │ " + Reset

	var out strings.Builder
	out.WriteString(appendSegment(identity, contextBar, sep))
	for _, seg := range []string{quota5h, quotaWeekly, cost, statusIndicator, updateIndicator} {
		if seg != "" {
			out.WriteString(sep + seg)
		}
	}
	return out.String()
}

// UpdateIndicator returns a green arrow hyperlinked to the GitHub release page.
// Returns "" when tag is empty.
func UpdateIndicator(tag string) string {
	if tag == "" {
		return ""
	}
	url := "https://github.com/fredrikaverpil/agyline/releases/tag/" + tag
	return hyperlink(url, Green+"↑"+Reset)
}

// PRIndicator returns a dim "PR" label followed by a status-colored, underlined
// PR number hyperlinked to the PR URL. Returns "" when p is nil or has no valid
// number.
func PRIndicator(p *pr.Response) string {
	if p == nil || p.Number <= 0 {
		return ""
	}

	var color string
	switch p.Status {
	case pr.StatusReady:
		color = Green
	case pr.StatusFailing:
		color = Red
	case pr.StatusMerged:
		color = Magenta
	case pr.StatusDraft, pr.StatusClosed:
		color = Dim
	default:
		color = Yellow
	}

	num := color + Underline + fmt.Sprintf("#%d", p.Number) + Reset
	if p.URL != "" {
		num = hyperlink(p.URL, num)
	}
	return Dim + "PR" + Reset + " " + num
}

// ResetTime formats an RFC3339 reset timestamp, showing just HH:MM if it is
// today in local time, or "Mon 15:04" if it is a different day.
func ResetTime(iso string, now time.Time) string {
	if iso == "" {
		return ""
	}
	target, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	local := target.Local()
	y1, m1, d1 := now.Local().Date()
	y2, m2, d2 := local.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return local.Format("15:04")
	}
	return local.Format("Mon 15:04")
}

// StatusIndicator returns a colored fire icon with severity bars for service
// disruptions, optionally wrapped in an OSC 8 hyperlink to statusURL.
// Returns "" for "none", unknown indicators, or empty input.
func StatusIndicator(indicator, statusURL string) string {
	var text string
	switch indicator {
	case "minor":
		text = Orange + "🔥▂" + Reset
	case "major":
		text = Orange + "🔥▄▂" + Reset
	case "critical":
		text = Orange + "🔥▆▄▂" + Reset
	default:
		return ""
	}
	if statusURL == "" {
		return text
	}
	return hyperlink(statusURL, text)
}

// hyperlink wraps text in an OSC 8 terminal hyperlink.
func hyperlink(url, text string) string {
	return "\033]8;;" + url + "\a" + text + "\033]8;;\a"
}

// Cost formats a USD cost value for display (e.g. "$1.23").
func Cost(usd float64) string {
	return fmt.Sprintf("$%.2f", usd)
}

// cwdName extracts the last path segment from cwd as the folder name.
func cwdName(cwd string, maxLen int) string {
	// Normalize separators for cross-platform support.
	name := filepath.Base(strings.ReplaceAll(cwd, `\`, "/"))
	switch {
	case name == "." || name == "/" || name == `\`:
		return ""
	case len(name) == 2 && name[1] == ':':
		// Bare Windows drive letter (e.g. "C:") — root of a drive.
		return ""
	}
	return compactName(name, maxLen)
}

// compactName truncates name to maxLen runes using a Unicode ellipsis.
func compactName(name string, maxLen int) string {
	if maxLen <= 0 {
		return name
	}
	runes := []rune(name)
	if len(runes) <= maxLen {
		return name
	}
	if maxLen == 1 {
		return "…"
	}
	half := (maxLen - 1) / 2
	return string(runes[:half]) + "…" + string(runes[len(runes)-(maxLen-1-half):])
}

// truncateTitle normalizes whitespace and truncates title from the end to maxLen runes.
func truncateTitle(title string, maxLen int) string {
	clean := strings.Join(strings.Fields(title), " ")
	if clean == "" || maxLen <= 0 {
		return clean
	}
	runes := []rune(clean)
	if len(runes) <= maxLen {
		return clean
	}
	if maxLen == 1 {
		return "…"
	}
	return strings.TrimRight(string(runes[:maxLen-1]), " ") + "…"
}
