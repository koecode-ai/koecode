// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// backgroundCLI is the CLI testdata/background was recorded with
// (session.TestRecordClaudeCancels, cases background-command and
// background-monitor).
var backgroundCLI = agentkit.Version("2.1.341")

// The CLI wakes up by itself when a command a turn left in the background
// ends (Bash with run_in_background, a Monitor). The recordings (CLI 2.1.341)
// show the CLI's own record of that work: the turn's Stop lists it in
// background_tasks (status running), the command's end comes as a
// <task-notification> naming its task id (and as the CLI's report clearing
// that task, OSC 7501 with its id), and the Stop of the turn the CLI opens
// for it lists none. The provider reports the list with each end of turn, and
// each task's end.
func TestRecordedBackgroundWorkOutlivesTheTurn(t *testing.T) {
	for _, c := range []struct{ name, id, kind string }{
		{"command", "bvy4lpcrk", "shell"},
		{"monitor", "bw25cygxc", "monitor"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := replayDir(t, filepath.Join("testdata", "background", c.name), backgroundCLI,
				func(recordedEntry) bool { return true }, timedTranscript)
			evs := r.all()
			ends := ofKind(evs, provider.EvProcessingFinished)
			if len(ends) < 2 {
				t.Fatalf("%d ends of turn, want at least two", len(ends))
			}
			first, last := ends[0], ends[len(ends)-1]
			want := []provider.BackgroundTask{{ID: c.id, Kind: c.kind}}
			if !first.BackgroundKnown || !slices.Equal(first.Background, want) {
				t.Fatalf("first end of turn: background %v (known %v), want %v", first.Background, first.BackgroundKnown, want)
			}
			if !last.BackgroundKnown || len(last.Background) != 0 {
				t.Fatalf("last end of turn: background %v (known %v), want none", last.Background, last.BackgroundKnown)
			}
			// The task's end comes before the last end of turn.
			i := slices.IndexFunc(evs, func(e provider.Event) bool {
				return e.Kind == provider.EvSubagentStopped && e.SubagentID == c.id
			})
			j := slices.IndexFunc(evs, func(e provider.Event) bool {
				return e.Kind == provider.EvProcessingFinished && e.BackgroundKnown && len(e.Background) == 0
			})
			if i < 0 || i > j {
				t.Fatalf("the task's end at %d, the last end of turn at %d", i, j)
			}
		})
	}
}

// An end of turn from a CLI that lists no background_tasks (before
// 2.1.330 or so) says nothing of the work in the background: the engine
// keeps what it knew, and a subagent still counts through its own events.
func TestStopWithoutBackgroundTasksSaysNothing(t *testing.T) {
	tr := newTranslator("")
	evs := tr.Translate(tuihooks.HookEvent{HookEventName: "Stop", SessionID: "s"})
	if len(evs) != 1 || evs[0].Kind != provider.EvProcessingFinished || evs[0].BackgroundKnown {
		t.Fatalf("events %+v, want an end of turn that knows no background work", evs)
	}
	ev, err := tuihooks.ParseHookEvent([]byte(`{"hook_event_name":"Stop","session_id":"s","background_tasks":[` +
		`{"id":"a1","type":"subagent","status":"running"},{"id":"b1","type":"shell","status":"completed"},` +
		`{"id":"m1","type":"monitor","status":"running"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	evs = tr.Translate(ev)
	want := []provider.BackgroundTask{{ID: "a1", Kind: "subagent"}, {ID: "m1", Kind: "monitor"}}
	if len(evs) != 1 || !evs[0].BackgroundKnown || !slices.Equal(evs[0].Background, want) {
		t.Fatalf("events %+v, want the running tasks %v", evs, want)
	}
}
