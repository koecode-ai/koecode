// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
)

// A hook newer than MinVersion is installed only from the version that
// knows it; every other hook goes to every CLI the provider runs.
func TestSettingsHooksByVersion(t *testing.T) {
	hooksOf := func(v agentkit.Version) []string {
		t.Helper()
		data, err := SettingsJSON("http://127.0.0.1:1/h", v, false, false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var s struct {
			Hooks map[string]json.RawMessage `json:"hooks"`
		}
		if err := json.Unmarshal(data, &s); err != nil {
			t.Fatal(err)
		}
		var names []string
		for n := range s.Hooks {
			names = append(names, n)
		}
		return names
	}
	for _, h := range HookEvents {
		if h.Since.Known() && !h.Since.AtLeast(MinVersion) {
			t.Errorf("%s names %s, older than MinVersion %s: every CLI the provider runs knows it", h.Name, h.Since, MinVersion)
		}
	}
	if got := len(hooksOf(MinVersion)); got != len(HookEvents) {
		t.Errorf("%s gets %d hooks, want all %d", MinVersion, got, len(HookEvents))
	}
	n := MinVersion.Numbers()
	newer := agentkit.NewVersion(n[0], n[1], n[2]+2)
	saved := HookEvents
	t.Cleanup(func() { HookEvents = saved })
	HookEvents = append(slices.Clip(saved), tuihooks.HookSpec{Name: "FutureHook", Since: newer})
	if slices.Contains(hooksOf(MinVersion), "FutureHook") {
		t.Errorf("FutureHook installed on %s, older than %s", MinVersion, newer)
	}
	if !slices.Contains(hooksOf(newer), "FutureHook") {
		t.Errorf("FutureHook not installed on %s", newer)
	}
}

// A prompt typed in the terminal while a turn ran (2.1.337): its
// UserPromptSubmit carries the running turn's prompt_id. It opens no
// second turn, closes no request, and is the turn's absorbed prompt.
func TestRecordedPromptMidTurn(t *testing.T) {
	r := replayInterrupt(t, "mid-turn")
	evs := r.all()
	if n := len(ofKind(evs, provider.EvProcessingStarted)); n != 1 {
		t.Errorf("turns opened = %d, want 1", n)
	}
	abs := ofKind(evs, provider.EvPromptAbsorbed)
	if len(abs) != 1 || abs[0].Text != "Also reply with the single word EXTRA." || abs[0].MessageID == "" {
		t.Fatalf("absorbed = %+v", abs)
	}
	if n := len(ofKind(evs, provider.EvPromptSubmitted)); n != 1 {
		t.Errorf("prompts submitted = %d, want 1 (the turn's own)", n)
	}
	if n := len(ofKind(evs, provider.EvPermissionResolved)); n != 0 {
		t.Errorf("requests closed = %d", n)
	}
	if n := len(ofKind(evs, provider.EvProcessingFinished)); n != 1 {
		t.Errorf("turn ends = %d, want 1", n)
	}
	// The transcript's line of the absorbed prompt pairs with the hook's.
	if last := evs[len(evs)-1]; last.Kind != 0 {
		t.Errorf("last event = %v", last.Kind)
	}
}

// A prompt typed as the turn's Stop came has a new prompt_id: it opens
// the next turn.
func TestRecordedPromptAfterStop(t *testing.T) {
	r := replayInterrupt(t, "after-stop")
	evs := r.all()
	if n := len(ofKind(evs, provider.EvProcessingStarted)); n != 2 {
		t.Errorf("turns opened = %d, want 2", n)
	}
	if n := len(ofKind(evs, provider.EvPromptAbsorbed)); n != 0 {
		t.Errorf("absorbed = %d", n)
	}
	if n := len(ofKind(evs, provider.EvProcessingFinished)); n != 2 {
		t.Errorf("turn ends = %d, want 2", n)
	}
}

// The recorded UserPromptSubmit of a turn delivered again after its Stop
// (an async hook that came late): it opens nothing and closes nothing.
// The real CLI could not be made to deliver it late, so the replay
// repeats the recorded body after the turn's Stop.
func TestRecordedLatePromptOfAnEndedTurn(t *testing.T) {
	r := replayInterrupt(t, "after-stop")
	s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping()})
	s.Route = bareRoute(t)
	var late tuihooks.HookEvent
	for _, e := range r.entries {
		var ev tuihooks.HookEvent
		if e.Hook == "UserPromptSubmit" || e.Hook == "Stop" {
			if err := json.Unmarshal(e.Body, &ev); err != nil {
				t.Fatal(err)
			}
			ev.TranscriptPath = ""
			s.OnHook(ev)
			if late.PromptID == "" && e.Hook == "UserPromptSubmit" {
				late = ev
			}
		}
	}
	if late.PromptID == "" {
		t.Fatal("no prompt_id in the recording")
	}
	s.Requests.Started(tuihooks.HookEvent{ToolUseID: "T1", ToolName: "Bash"})
	s.Requests.Asked(tuihooks.HookEvent{ToolName: "Bash"})
	var (
		mu  sync.Mutex
		all []provider.Event
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range s.Queue.Out() {
			mu.Lock()
			all = append(all, ev)
			mu.Unlock()
		}
	}()
	// upTo is the events after the previous mark, up to the mark pushed now.
	from := 0
	upTo := func(mark string) []provider.Event {
		t.Helper()
		s.Queue.Push(provider.Event{Text: mark})
		var out []provider.Event
		testutil.Eventually(t, mark, 5*time.Second, func() bool {
			mu.Lock()
			defer mu.Unlock()
			for i := from; i < len(all); i++ {
				if all[i].Kind == 0 && all[i].Text == mark {
					out = append([]provider.Event(nil), all[from:i]...)
					from = i + 1
					return true
				}
			}
			return false
		})
		return out
	}
	upTo("(replayed)")
	s.OnHook(late)
	if evs := upTo("(late)"); len(evs) != 1 || evs[0].Kind != 0 || evs[0].HookName != "UserPromptSubmit" {
		t.Fatalf("late prompt gave %+v, want only its log", evs)
	}
	// Without prompt_id, the same prompt opens a turn too, and closes the open
	// request.
	late.PromptID = ""
	s.OnHook(late)
	if evs := upTo("(no id)"); len(ofKind(evs, provider.EvProcessingStarted)) != 1 || len(ofKind(evs, provider.EvPermissionResolved)) != 1 {
		t.Fatalf("prompt with no prompt_id gave %+v", evs)
	}
	s.Queue.Close()
	<-done
}
