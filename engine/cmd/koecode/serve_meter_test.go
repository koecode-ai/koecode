// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The subscription meter on a whole engine: fakecodex answers the one
// account/rateLimits/read at start and sends account/rateLimits/updated
// before each turn ($FAKECODEX_RATE_LIMITS); a KoeWire client
// reads the meter and gets its changes and one warning
// per window and period; an ACP and an OpenCode session publish nothing.

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/testutil"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	fcscript "koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	ocprovider "koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// rlWindow is a Codex RateLimitWindow.
func rlWindow(pct, mins int, resets time.Time) map[string]any {
	return map[string]any{"usedPercent": pct, "windowDurationMins": mins, "resetsAt": resets.Unix()}
}

// meterWatch is a KoeWire client whose every frame is kept: the meter's events
// arrive between the calls.
type meterWatch struct {
	c      *testclient.KoeWire
	frames []koewire.Frame
}

// usage is the agents.subscription_usage of the client, keeping the
// frames that came before the result.
func (w *meterWatch) usage(t *testing.T) []koewire.SubscriptionUsage {
	t.Helper()
	res, frames := w.c.CallKeep(koewire.MethodAgentsSubscriptionUsage, nil)
	w.frames = append(w.frames, frames...)
	if res.Error != nil {
		t.Fatalf("agents.subscription_usage: %+v", res.Error)
	}
	out, err := koewire.RPCAgentsSubscriptionUsage.ParseResult(res)
	if err != nil {
		t.Fatal(err)
	}
	return out.Agents
}

// windows is the agent's windows by id, as percent (-1 when absent).
func meterPercents(list []koewire.SubscriptionUsage, agent string) map[string]int64 {
	out := map[string]int64{}
	for _, a := range list {
		if a.AgentID != agent {
			continue
		}
		for _, w := range a.Windows {
			out[w.ID] = -1
			if w.UsedPercent != nil {
				out[w.ID] = *w.UsedPercent
			}
		}
	}
	return out
}

// warnings are the agents.subscription_warning the client got.
func (w *meterWatch) warnings() []koewire.SubscriptionWarning {
	var out []koewire.SubscriptionWarning
	for _, f := range w.frames {
		if m, ok := f.Msg.(*koewire.AgentsSubscriptionWarning); ok {
			out = append(out, m.Warning)
		}
	}
	return out
}

// changed counts the agents.subscription_usage_changed the client got.
func (w *meterWatch) changed() int {
	n := 0
	for _, f := range w.frames {
		if _, ok := f.Msg.(*koewire.AgentsSubscriptionUsageChanged); ok {
			n++
		}
	}
	return n
}

// waitPercents polls the meter until the agent's windows are want.
func (w *meterWatch) waitPercents(t *testing.T, agent string, want map[string]int64) []koewire.SubscriptionUsage {
	t.Helper()
	var list []koewire.SubscriptionUsage
	testutil.Eventually(t, fmt.Sprintf("the meter at %v", want), 20*time.Second, func() bool {
		list = w.usage(t)
		got := meterPercents(list, agent)
		if len(got) != len(want) {
			return false
		}
		for k, v := range want {
			if got[k] != v {
				return false
			}
		}
		return true
	})
	return list
}

// TestServeSubscriptionMeter.
func TestServeSubscriptionMeter(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	now := time.Now()
	r1, r1next, r2 := now.Add(3*time.Hour), now.Add(8*time.Hour), now.Add(6*24*time.Hour)
	snap := func(primary, secondary map[string]any) json.RawMessage {
		m := map[string]any{}
		if primary != nil {
			m["primary"] = primary
		}
		if secondary != nil {
			m["secondary"] = secondary
		}
		b, _ := json.Marshal(m)
		return b
	}
	script, _ := json.Marshal(map[string]any{
		"read": snap(rlWindow(42, 300, r1), rlWindow(80, 10080, r2)),
		"turns": []json.RawMessage{
			snap(rlWindow(45, 300, r1), nil),     // partial: secondary stays
			snap(rlWindow(91, 300, r1), nil),     // past 90 %: one warning
			snap(rlWindow(95, 300, r1), nil),     // same period: none
			snap(rlWindow(92, 300, r1next), nil), // the next period: again
			snap(nil, rlWindow(85, 10080, r2)),   // the other window, under
		},
	})
	cx, _ := cxprovider.New(t, "", "FAKECODEX_RATE_LIMITS="+string(script))
	oc, _ := ocprovider.New(t, "text")
	path := newAgentPath(t)
	path.install(t, "gemini", fakeacp.Script{Turns: []fakeacp.Turn{{When: "hola", Steps: []fakeacp.Step{{Text: "ok"}}}}})
	r := startServeAt(t, t.TempDir(), t.TempDir(), fcscript.Script{}, path.hooks, cx, oc)

	w := &meterWatch{c: r.dialKoeWire(t)}
	// ctl sends the prompts: Call drops the frames before its result, and
	// w must keep every one.
	ctl := r.dialKoeWire(t)
	if list := w.usage(t); len(list) != 0 {
		t.Fatalf("a meter before any agent reported: %+v", list)
	}

	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	gemini := createSession(t, ctl, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("gemini-s"), Agent: ptrTo("gemini")})
	ocKind := koewire.AgentProviderOpencode
	opencodeS := createSession(t, ctl, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("opencode-s"), Provider: &ocKind, Model: ptrTo(ocprovider.Model)})
	for _, s := range []koewire.Session{gemini, opencodeS} {
		waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })
	}
	sendPrompt(t, ctl, gemini.ID, "G1", "hola")
	sendPrompt(t, ctl, opencodeS.ID, "O1", "Say hello.")
	waitIdle(t, r, gemini.ID, "ACP's turn over")

	// the read at start gives both windows, labelled.
	codexS := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "codex-s", "--provider", "codex")
	waitShow(t, r, codexS.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })
	list := w.waitPercents(t, "codex", map[string]int64{"primary": 42, "secondary": 80})
	if len(list) != 1 {
		// OpenCode and ACP have no windows, not even 0 %.
		t.Errorf("agents other than Codex in the meter: %+v", list)
	}
	for _, win := range list[0].Windows {
		label, mins, resets := "usage_window_five_hour", int64(300), r1
		if win.ID == "secondary" {
			label, mins, resets = "usage_window_weekly", 10080, r2
		}
		if win.Label.Code != label || win.DurationMins == nil || *win.DurationMins != mins ||
			win.ResetsAt == nil || *win.ResetsAt != resets.Unix()*1000 {
			t.Errorf("window %+v", win)
		}
	}

	// a partial update keeps the window it leaves out.
	sendPrompt(t, ctl, codexS.ID, "M1", "uno")
	w.waitPercents(t, "codex", map[string]int64{"primary": 45, "secondary": 80})
	waitIdle(t, r, codexS.ID, "the first turn over")

	// past 90 % warns once; 95 % of the same period does not.
	sendPrompt(t, ctl, codexS.ID, "M2", "dos")
	w.waitPercents(t, "codex", map[string]int64{"primary": 91, "secondary": 80})
	waitIdle(t, r, codexS.ID, "the second turn over")
	sendPrompt(t, ctl, codexS.ID, "M3", "tres")
	w.waitPercents(t, "codex", map[string]int64{"primary": 95, "secondary": 80})
	waitIdle(t, r, codexS.ID, "the third turn over")
	if ws := w.warnings(); len(ws) != 1 {
		t.Fatalf("warnings = %+v, want one", ws)
	} else {
		x := ws[0]
		if x.AgentID != "codex" || x.Window.ID != "primary" || x.Message.Code != "subscription_usage_warning" ||
			fmt.Sprint(x.Message.Args["percent"]) != "91" {
			t.Errorf("warning %+v", x)
		}
	}

	// The next period past 90 % warns again; the other window under it
	// does not.
	sendPrompt(t, ctl, codexS.ID, "M4", "cuatro")
	w.waitPercents(t, "codex", map[string]int64{"primary": 92, "secondary": 80})
	waitIdle(t, r, codexS.ID, "the fourth turn over")
	sendPrompt(t, ctl, codexS.ID, "M5", "cinco")
	w.waitPercents(t, "codex", map[string]int64{"primary": 92, "secondary": 85})
	if ws := w.warnings(); len(ws) != 2 || ws[1].Window.ID != "primary" || ws[1].Window.ResetsAt == nil ||
		*ws[1].Window.ResetsAt != r1next.Unix()*1000 {
		t.Errorf("warnings = %+v, want a second one for the next period", ws)
	}
	if w.changed() == 0 {
		t.Error("no agents.subscription_usage_changed")
	}
}

// TestServeSubscriptionMeterClaude: an interactive Claude
// Code session's status line data, through the engine's statusLine in
// --settings, gives the meter Claude Code's two windows, and the weekly one
// past 90 % warns.
func TestServeSubscriptionMeterClaude(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	r5h, r7d := time.Now().Add(2*time.Hour), time.Now().Add(4*24*time.Hour)
	turn := []fcscript.Step{
		{StatusLine: map[string]any{"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 23.5, "resets_at": r5h.Unix()},
			"seven_day": map[string]any{"used_percentage": 91, "resets_at": r7d.Unix()},
		}}},
		fcscript.Stop(),
	}
	r := startServeAt(t, t.TempDir(), t.TempDir(), fcscript.Script{Turns: [][]fcscript.Step{turn}}, nil)
	w := &meterWatch{c: r.dialKoeWire(t)}
	ctl := r.dialKoeWire(t)
	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "claude-s")
	waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })
	sendPrompt(t, ctl, s.ID, "M1", "hola")
	list := w.waitPercents(t, "claude_code", map[string]int64{"five_hour": 24, "seven_day": 91})
	for _, win := range list[0].Windows {
		label, mins, resets := "usage_window_five_hour", int64(300), r5h
		if win.ID == "seven_day" {
			label, mins, resets = "usage_window_weekly", 10080, r7d
		}
		if win.Label.Code != label || win.DurationMins == nil || *win.DurationMins != mins ||
			win.ResetsAt == nil || *win.ResetsAt != resets.Unix()*1000 {
			t.Errorf("window %+v", win)
		}
	}
	testutil.Eventually(t, "the weekly warning", 10*time.Second, func() bool {
		w.usage(t)
		return len(w.warnings()) == 1
	})
	if x := w.warnings()[0]; x.AgentID != "claude_code" || x.Window.ID != "seven_day" {
		t.Errorf("warning %+v", x)
	}
}
