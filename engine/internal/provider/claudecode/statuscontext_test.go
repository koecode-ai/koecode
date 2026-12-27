// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bufio"
	"os"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// contextRoute is a route of conversation conv-1 whose status line's
// context and windows go to the slices it returns (its side handler calls
// them before it returns).
func contextRoute(t *testing.T) (*tuihooks.HookRoute, *[]provider.TokenUsage, *[]provider.SubscriptionReport) {
	t.Helper()
	srv, err := tuihooks.StartHookServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	var usages []provider.TokenUsage
	var reports []provider.SubscriptionReport
	route, err := srv.Register(claudeRoute(tuihooks.HookRouteConfig{
		SessionID: "S1", AgentSessionID: "conv-1", Cwd: t.TempDir(),
		Side: map[string]tuihooks.SideHandler{statusSide: statusHandler(
			func(r provider.SubscriptionReport) { reports = append(reports, r) },
			func(u provider.TokenUsage) { usages = append(usages, u) },
		)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return route, &usages, &reports
}

// recordedContext replays a recording of the status line's data, as the
// CLI piped it to the statusLine command (paths, ids, cost and rate
// limits replaced): at start, after a prompt and its answer, after
// /compact, and after a second prompt and answer. Each line tells the
// context as a whole: the tokens while the CLI has an answer, and none
// (null and 0) at start and after /compact, which removes the context of
// before. It returns the usages and how many subscription reports came.
func recordedContext(t *testing.T, path string) ([]provider.TokenUsage, int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	route, usages, reports := contextRoute(t)
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	lines := 0
	for sc.Scan() {
		if err := route.Side(statusSide, sc.Bytes()); err != nil {
			t.Fatalf("line %d: %v", lines+1, err)
		}
		lines++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(*usages) != lines {
		t.Fatalf("%d lines gave %d usages", lines, len(*usages))
	}
	return *usages, len(*reports)
}

// contextWant is a line's context: -1 for none.
type contextWant struct{ context, pct int64 }

// checkContext compares the usages with wants.
func checkContext(t *testing.T, usages []provider.TokenUsage, wants []contextWant) {
	t.Helper()
	if len(usages) != len(wants) {
		t.Fatalf("%d usages, want %d", len(usages), len(wants))
	}
	for i, u := range usages {
		w := wants[i]
		if !u.ContextStated || u.Unknown != provider.CountsAll {
			t.Errorf("line %d: %+v", i+1, u)
			continue
		}
		gotCtx, gotPct := int64(-1), int64(-1)
		if u.Context != nil {
			gotCtx = *u.Context
		}
		if u.CompactionPercent != nil {
			gotPct = int64(*u.CompactionPercent)
		}
		if gotCtx != w.context || gotPct != w.pct {
			t.Errorf("line %d: context %d, percent %d; want %d, %d", i+1, gotCtx, gotPct, w.context, w.pct)
		}
	}
}

// Claude Code 2.1.336 (Haiku 5.5, a 1M window whose auto-compact window is
// 400K): used_percentage is of the auto-compact window, 13 for 50,609
// tokens (5 % of context_window_size, 1,000,000), and the engine passes it
// on as it comes.
func TestStatusLineCompactionWindowPercent(t *testing.T) {
	usages, reports := recordedContext(t, "testdata/statusline/compact-claude-2.1.336.jsonl")
	none := contextWant{-1, -1}
	checkContext(t, usages, []contextWant{none, none, none, {50609, 13}, {50609, 13}, none, {51409, 13}})
	// The rate limits still reach the meter: every line from the third on
	// has them.
	if reports != len(usages)-2 {
		t.Errorf("%d subscription reports, want %d", reports, len(usages)-2)
	}
}

// Claude Code 2.1.330: its used_percentage is of the model's whole window
// (4 for 39,415 of 1,000,000), which says nothing of when it compacts, so
// the engine keeps the tokens and drops the percent.
func TestStatusLineOlderCLIHasNoPercent(t *testing.T) {
	usages, reports := recordedContext(t, "testdata/statusline/compact-claude-2.1.330.jsonl")
	none := contextWant{-1, -1}
	checkContext(t, usages, []contextWant{none, none, {39415, -1}, {39415, -1}, none, {40873, -1}, {40873, -1}})
	if reports != len(usages)-1 {
		t.Errorf("%d subscription reports, want %d", reports, len(usages)-1)
	}
}

// The percent is passed on only from CompactionWindowSince: a version
// before it, or one that cannot be read, keeps the tokens alone.
func TestStatusLineVersionGate(t *testing.T) {
	ctx := `"context_window":{"total_input_tokens":10,"context_window_size":1000000,"used_percentage":12.6}`
	for _, c := range []struct {
		version string
		pct     bool
	}{{"2.1.336", true}, {"2.1.400", true}, {"2.2.0", true}, {"3.0.0", true},
		{"2.1.335", false}, {"2.0.999", false}, {"", false}, {"dev", false}} {
		route, usages, _ := contextRoute(t)
		body := `{"session_id":"conv-1","version":"` + c.version + `",` + ctx + `}`
		if err := route.Side(statusSide, []byte(body)); err != nil {
			t.Fatal(err)
		}
		if len(*usages) != 1 || *(*usages)[0].Context != 10 {
			t.Fatalf("%q: %+v", c.version, *usages)
		}
		got := (*usages)[0].CompactionPercent
		if c.pct != (got != nil) || got != nil && *got != 12.6 {
			t.Errorf("%q: percent %v, want one: %v", c.version, got, c.pct)
		}
	}
}

// Data with no context_window (the docs' example without it) tells no
// context, and data of another conversation is dropped.
func TestStatusLineContextFiltered(t *testing.T) {
	route, usages, _ := contextRoute(t)
	ctx := `"context_window":{"total_input_tokens":10,"context_window_size":200000,"used_percentage":12.6}`
	for _, body := range []string{
		statusData,
		`{"session_id":"conv-2",` + ctx + `}`,
	} {
		if err := route.Side(statusSide, []byte(body)); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
	}
	if len(*usages) != 0 {
		t.Fatalf("reported %+v", *usages)
	}
	if err := route.Side(statusSide, []byte(`{"session_id":"conv-1","version":"2.1.336",`+ctx+`}`)); err != nil {
		t.Fatal(err)
	}
	if len(*usages) != 1 || *(*usages)[0].CompactionPercent != 12.6 || *(*usages)[0].Context != 10 {
		t.Fatalf("reported %+v", *usages)
	}
}
