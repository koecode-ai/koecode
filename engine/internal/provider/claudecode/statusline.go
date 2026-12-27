// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// The status line of an interactive session is the meter's source in
// Claude Code, and the one source of how full its context is: the CLI
// pipes its data (with rate_limits, on a Pro or Max subscription after the
// first answer, and context_window) to the statusLine command on every
// refresh: on start, on each message, after /compact and on the user's
// refreshInterval (code.claude.com/docs/en/statusline). The engine's --settings sets a statusLine, `koecode
// statusline` (selfcmd.StatusLineCommand), that POSTs that data to the
// session's hook route (statusPathSuffix) and runs, with the same input,
// the user's own statusLine: the terminal shows what it would without
// KoeCode, and nothing when the user has none.
// Settings passed with --settings outrank the user's and the project's,
// which is why the wrapper runs theirs itself; a statusLine set by the
// organisation's managed settings outranks the engine's, and then the
// meter gets nothing from it.

// statusSide is the side path of the status line's data on the session's
// hook route; statusPathSuffix is the route's URL to it:
// /hook/<secret>/status.
const (
	statusSide       = "status"
	statusPathSuffix = "/" + statusSide
)

// UserStatusLine is the statusLine the user configured for the project,
// looked up as the CLI does among the files the engine may read: the
// project's .claude/settings.local.json, then its .claude/settings.json,
// then home's .claude/settings.json. nil when none has one with a command.
func UserStatusLine(home, cwd string) map[string]any {
	var paths []string
	if cwd != "" {
		paths = append(paths,
			filepath.Join(cwd, ".claude", "settings.local.json"),
			filepath.Join(cwd, ".claude", "settings.json"))
	}
	if home != "" {
		paths = append(paths, filepath.Join(home, ".claude", "settings.json"))
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var settings struct {
			StatusLine map[string]any `json:"statusLine"`
		}
		if json.Unmarshal(data, &settings) != nil || settings.StatusLine == nil {
			continue
		}
		if cmd, _ := settings.StatusLine["command"].(string); strings.TrimSpace(cmd) != "" {
			return settings.StatusLine
		}
	}
	return nil
}

// statusLineData is what the engine reads of the status line's data.
type statusLineData struct {
	SessionID     string                         `json:"session_id"`
	Version       string                         `json:"version"`
	RateLimits    map[string]statusLineRateLimit `json:"rate_limits"`
	ContextWindow *statusLineContext             `json:"context_window"`
}

// statusLineContext is what the engine reads of context_window, the
// context of the CLI's latest answer: total_input_tokens is its input,
// cache reads and cache writes, and used_percentage the CLI's own
// percentage of those tokens only. Before the first answer and after
// /compact, until the next one, the percentages are null and the totals 0
// (testdata/statusline). context_window_size, the model's whole window, is
// not read: it says nothing of when the CLI compacts.
type statusLineContext struct {
	TotalInputTokens *int64   `json:"total_input_tokens"`
	UsedPercentage   *float64 `json:"used_percentage"`
}

// CompactionWindowSince is the first CLI version whose used_percentage is
// of the auto-compact window (code.claude.com/docs/en/statusline: «Before
// v2.1.336, used_percentage was a percentage of context_window_size»,
// measured in testdata/statusline). An older or unknown CLI's is of the
// model's whole window, which it compacts long before filling, so the
// engine does not pass it on.
var CompactionWindowSince = agentkit.Version("2.1.336")

type statusLineRateLimit struct {
	UsedPercentage *float64 `json:"used_percentage"`
	// ResetsAt is in Unix seconds.
	ResetsAt *float64 `json:"resets_at"`
}

// windowMins are the lengths of the windows Claude Code names, in its
// status line and in rate_limit_event.
var windowMins = map[string]int64{"five_hour": 5 * 60, "seven_day": 7 * 24 * 60}

// subscriptionWindow is the meter's window id with pct used (0–100) and
// the reset in Unix seconds; false when it says nothing.
func subscriptionWindow(id string, pct, resetSecs *float64, warning bool) (provider.SubscriptionWindow, bool) {
	w := provider.SubscriptionWindow{ID: id, DurationMins: windowMins[id], Warning: warning}
	if pct != nil && !math.IsNaN(*pct) {
		p := *pct
		w.UsedPercent = &p
	}
	if resetSecs != nil && *resetSecs > 0 {
		w.ResetsAt = time.Unix(int64(*resetSecs), 0)
	}
	return w, w.UsedPercent != nil || !w.ResetsAt.IsZero() || w.Warning
}

// statusLineReport is the meter's report of the status line's data; nil
// when it has no rate_limits (an API key, before the first answer). Fields
// the engine does not know are ignored.
func statusLineReport(rl map[string]statusLineRateLimit) *provider.SubscriptionReport {
	r := provider.SubscriptionReport{Source: provider.SourceStatusLine}
	for id, l := range rl {
		if id == "" {
			continue
		}
		if w, ok := subscriptionWindow(id, l.UsedPercentage, l.ResetsAt, false); ok {
			r.Windows = append(r.Windows, w)
		}
	}
	if len(r.Windows) == 0 {
		return nil
	}
	return &r
}

// statusLineContextUsage is the session's usage of context_window, told
// by a CLI of version (the data's own "version"): the context as a whole
// (TokenUsage.ContextStated), with the tokens only while the CLI tells a
// percentage, so a /compact removes the ones of before, and the CLI's
// percentage only from CompactionWindowSince on; nil when the data has no
// context_window. The engine never works the percentage out itself.
func statusLineContextUsage(c *statusLineContext, version string) *provider.TokenUsage {
	if c == nil {
		return nil
	}
	u := provider.TokenUsage{Unknown: provider.CountsAll, ContextStated: true}
	if p := c.UsedPercentage; p != nil && !math.IsNaN(*p) && !math.IsInf(*p, 0) {
		if v, ok := parseCLIVersion([]byte(version)); ok && v.AtLeast(CompactionWindowSince) {
			u.CompactionPercent = new(*p)
		}
		if n := c.TotalInputTokens; n != nil && *n >= 0 {
			u.Context = new(*n)
		}
	}
	return &u
}

// statusHandler is the side handler of the status line's data
// (statusSide): data of the route's conversation gives its context to
// contextUsage, as a usage with no counts, and its subscription windows to
// status; data of another conversation is dropped, as hooks are. nil
// callbacks drop what they would get.
func statusHandler(status func(provider.SubscriptionReport), contextUsage func(provider.TokenUsage)) tuihooks.SideHandler {
	return func(conversation string, body []byte) error {
		var d statusLineData
		if err := json.Unmarshal(body, &d); err != nil {
			return err
		}
		if d.SessionID == "" || d.SessionID != conversation {
			return nil
		}
		if u := statusLineContextUsage(d.ContextWindow, d.Version); u != nil && contextUsage != nil {
			contextUsage(*u)
		}
		if rep := statusLineReport(d.RateLimits); rep != nil && status != nil {
			status(*rep)
		}
		return nil
	}
}

// onStatusContext reports the context of the status line's data as the
// session's usage.
func (s *session) onStatusContext(u provider.TokenUsage) {
	s.Queue.Push(provider.Event{Kind: provider.EvUsage, Time: time.Now(), Usage: &u})
}
