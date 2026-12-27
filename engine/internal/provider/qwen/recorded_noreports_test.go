// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/fakeqwen/script"
)

// The OSC reports are a signal the engine only measures: without them,
// the session's turns start and end and its requests open and close as
// with them. The one exception, Ctrl+C typed in the terminal (which only
// OSC idle reports), is TestRecordedTypedCancel's.
func TestRecordedWithoutReports(t *testing.T) {
	kinds := providertest.EventKindNames(t, filepath.Join("..", "provider.go"))
	for _, name := range recordings.Names() {
		run := recordedScenarios[name]
		if run == nil {
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			golden, err := os.ReadFile(filepath.Join("testdata", "golden", "recorded-"+name+".events.golden"))
			if err != nil {
				t.Fatal(err)
			}
			r := startRecorded(t, name, script.EnvReplayPace+"="+goldenPace.String(), script.EnvNoReports+"=1")
			run(r)
			got := r.render(providertest.SettledEvents(t, r.d, eventsQuiet, recordedWait), kinds, "")
			if w, g := turnsAndRequests(string(golden)), turnsAndRequests(got); !slices.Equal(g, w) {
				t.Errorf("without reports:\n%s\nwith them (the golden):\n%s", strings.Join(g, "\n"), strings.Join(w, "\n"))
			}
		})
	}
}

// turnKinds are the events of a turn's start and end and of a request.
var turnKinds = []string{"EvProcessingStarted", "EvBackgroundTurnStarted", "EvProcessingFinished", "EvTurnInterrupted",
	"EvPermissionRequested", "EvPermissionResolved", "EvEnded", "EvStarted"}

// turnsAndRequests are the lines of a rendered event sequence that start
// or end a turn or open or close a request, each as its kind and, for a
// request, its tool and resolution.
func turnsAndRequests(rendered string) []string {
	var out []string
	for _, line := range strings.Split(rendered, "\n") {
		kind, rest, _ := strings.Cut(line, " ")
		if !slices.Contains(turnKinds, kind) {
			continue
		}
		for _, field := range []string{`"Tool":`, `"Resolution":`, `"Reason":`} {
			if _, v, ok := strings.Cut(rest, field); ok {
				v, _, _ = strings.Cut(v, ",")
				kind += " " + field + v
			}
		}
		out = append(out, kind)
	}
	return out
}

// TestRecordedTypedCancel: a Ctrl+C typed in the terminal (the cancel
// recording, the key typed by the person instead of pressed by the
// engine) ends the turn at OSC idle; without the reports nothing tells it
// until SessionEnd, which then ends it: the documented limit.
func TestRecordedTypedCancel(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		// atQuit: the turn ends only once /quit is typed.
		atQuit bool
	}{
		{"reports", nil, false},
		{"no reports", []string{script.EnvNoReports + "=1"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := startRecorded(t, "cancel", append([]string{script.EnvReplayPace + "=" + goldenPace.String()}, tc.env...)...)
			r.open("")
			r.d.Prompt("[slow] Count.")
			r.d.Next(provider.EvProcessingStarted)
			r.typed("\x03")
			r.replayed(1)
			// The CLI is at rest: its idle_prompt came, which ends nothing
			// for a Ctrl+C the engine did not press.
			if ended := slices.ContainsFunc(providertest.SettledEvents(t, r.d, eventsQuiet, recordedWait), turnEnd); ended == tc.atQuit {
				t.Errorf("the turn ended before /quit: %v, want %v; events: %s", ended, !tc.atQuit, r.d.Kinds())
			}
			if tc.atQuit {
				if err := r.d.S.SendPrompt(t.Context(), provider.Prompt{Text: "[text] Say hello."}); !errors.Is(err, provider.ErrBusy) {
					t.Errorf("a prompt while the typed cancel is unseen: %v, want ErrBusy", err)
				}
			}
			r.quit()
			// Without the reports, the CLI's end (SessionEnd) is what ends it.
			end := turnEnd
			if tc.atQuit {
				end = func(ev provider.Event) bool { return ev.Kind == provider.EvEnded }
			}
			if !slices.ContainsFunc(providertest.SettledEvents(t, r.d, eventsQuiet, recordedWait), end) {
				t.Errorf("the turn never ended: %s", r.d.Kinds())
			}
		})
	}
}

// turnEnd: ev ends a turn.
func turnEnd(ev provider.Event) bool {
	return ev.Kind == provider.EvTurnInterrupted || ev.Kind == provider.EvProcessingFinished
}
