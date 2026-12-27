// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"os"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/subscription"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// the rate_limit_event lines of testdata/ratelimit (one
// captured from Claude Code 2.1.329, the others the documented forms and
// one the engine does not know) go to the meter through printOutput.
func TestPrintRateLimitEvent(t *testing.T) {
	data, err := os.ReadFile("testdata/ratelimit/claude-2.1.329.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var got []provider.SubscriptionReport
	o := newPrintOutput("", &fakeClock{})
	o.subscription = func(r provider.SubscriptionReport) { got = append(got, r) }
	for _, line := range bytes.Split(data, []byte("\n")) {
		o.parse(line)
	}
	if len(got) != 3 {
		t.Fatalf("reports = %+v, want 3", got)
	}
	w := got[0].Windows
	if len(w) != 1 || w[0].ID != "seven_day" || w[0].UsedPercent == nil || *w[0].UsedPercent < 8.99 || *w[0].UsedPercent > 9.01 ||
		!w[0].ResetsAt.Equal(time.Unix(1795741200, 0)) || w[0].Warning || w[0].DurationMins != 7*24*60 {
		t.Fatalf("captured event = %+v", w)
	}
	// The same window lengths as the status line's.
	if w := got[1].Windows; len(w) != 1 || w[0].ID != "five_hour" || !w[0].Warning || *w[0].UsedPercent < 92.9 || w[0].DurationMins != 5*60 {
		t.Fatalf("allowed_warning = %+v", w)
	}
	// No percentage: only the reset, the meter keeps the one it has.
	if w := got[2].Windows; len(w) != 1 || w[0].UsedPercent != nil || w[0].ResetsAt.IsZero() {
		t.Fatalf("no utilization = %+v", w)
	}
}

// stopTimer is a meter timer that never fires.
type stopTimer struct{}

func (stopTimer) Stop() bool { return true }

// The rate_limit_event lines captured from Claude Code 2.1.330
// (testdata/ratelimit/claude-2.1.330.jsonl), each through the meter: the
// weekly window at 30 % with status allowed_warning (and no threshold, the
// window's own status allowed) is no warning for the user; at 92 %, past
// Claude's threshold of 75 % and the engine's 90 %, it is one, with its
// percentage. An allowed_warning with no percentage at all (none captured
// yet: built here) still warns, as «close».
func TestRateLimitWarningByPercent(t *testing.T) {
	data, err := os.ReadFile("testdata/ratelimit/claude-2.1.330.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	lines = append(lines, []byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":1795741200,"rateLimitType":"seven_day"}}`))
	want := []string{"", "subscription_usage_warning", "subscription_usage_warning_near"}
	for i, line := range lines {
		r := rateLimitEvent(line)
		if r == nil {
			t.Fatalf("line %d: no report", i+1)
		}
		var warned []koewire.SubscriptionWarning
		m := subscription.New(subscription.Options{
			Publish: func(msg koewire.Message) {
				if w, ok := msg.(*koewire.AgentsSubscriptionWarning); ok {
					warned = append(warned, w.Warning)
				}
			},
			Now:       func() time.Time { return time.Unix(1794800000, 0) },
			AfterFunc: func(time.Duration, func()) subscription.Timer { return stopTimer{} },
		})
		m.Report("claude_code", *r)
		switch {
		case want[i] == "" && len(warned) != 0:
			t.Errorf("line %d: warned %+v, want no warning", i+1, warned)
		case want[i] != "" && (len(warned) != 1 || warned[0].Message.Code != want[i]):
			t.Errorf("line %d: warned %+v, want %s", i+1, warned, want[i])
		}
	}
	// The 92 % window carries Claude's threshold, in percent.
	if r := rateLimitEvent(lines[1]); r.Windows[0].Threshold == nil || *r.Windows[0].Threshold != 75 {
		t.Errorf("threshold %v, want 75", r.Windows[0].Threshold)
	}
}
