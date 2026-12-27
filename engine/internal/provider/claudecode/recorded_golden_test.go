// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/recordings"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// The characterization of the provider over every recording of the TUI:
// each is replayed and driven as TestRecordedTurns drives it, and every
// event the session gave, normalized (recordedEvents), must stay the one
// in testdata/golden/recorded-<name>.events.golden. It pins what the
// provider does today, beyond what TestRecordedTurns asserts, so that
// moving its code elsewhere is seen to change nothing. Rewrite the files
// (testutil.EnvUpdateGolden) only for a change of behaviour meant as such.
//
// The session follows four sources at once: the hooks, which the CLI
// waits on, and three it does not wait on: the transcript, which the
// engine polls (DefaultTranscriptPoll), the status line and the reports
// to the terminal (OSC 7501). Replayed at full speed, a line of the last
// three may reach the session before or after the next hook, and when
// that hook changed the session's state (a turn that ended), the line
// then gives other events or none: which ones, and in which order, changes
// from run to run. (A conversation /clear replaces is read to its end
// first, TestSessionEndReadsTheTranscriptToItsEnd: its last lines come
// even without the pace.) So the replay waits
// goldenPace after each such line (script.EnvReplayPace), and the session
// has read it before the CLI goes on: what the session gives, and in
// which order, is then the same on every run.

// goldenPace is the wait of the replay after a line the CLI does not wait
// on: well over the transcript's poll and the reading of a report.
const goldenPace = 300 * time.Millisecond

// eventsQuiet is how long the session must give no event, after the
// replay ended, for its events to be complete.
const eventsQuiet = time.Second

func TestRecordedEventsGolden(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the goldens are of a Unix system's folders; TestRecordedTurns runs the same replays on Windows")
	}
	kinds := eventKindNames(t)
	for _, name := range recordings.Names() {
		if strings.HasPrefix(name, "print_") {
			continue
		}
		run := recordedTurns[name]
		t.Run(name, func(t *testing.T) {
			if run == nil {
				t.Fatalf("no test drives recording %s", name)
			}
			t.Parallel()
			d, log := replay(t, name, script.EnvReplayPace+"="+goldenPace.String())
			run(t, d)
			testutil.Eventually(t, "the end of the replay", recordedWait, func() bool {
				b, _ := os.ReadFile(log)
				return bytes.Contains(b, []byte("replay done"))
			})
			evs := settledEvents(t, d)
			got := recordedEvents(evs, kinds, eventPaths(t, d, evs))
			testutil.Golden(t, filepath.Join("testdata", "golden", "recorded-"+name+".events.golden"), got)
		})
	}
}

// settledEvents are the session's events once none came for eventsQuiet.
func settledEvents(t *testing.T, d *providertest.Driver) []provider.Event {
	t.Helper()
	return providertest.SettledEvents(t, d, eventsQuiet, recordedWait)
}

// eventPaths are the folders of this run, longest first, each with the
// placeholder that replaces it (providertest.RunPaths): the CLI's folder of
// transcripts for the project (the folder of the first conversation's
// transcript), then the project, the test's own temporary folder (which
// holds the CLI's home) and the system's, which the fake's temporary files
// are under.
func eventPaths(t *testing.T, d *providertest.Driver, evs []provider.Event) [][2]string {
	var first [][2]string
	for _, ev := range evs {
		if ev.Kind == provider.EvStarted && ev.TranscriptPath != "" {
			first = append(first, [2]string{filepath.Dir(ev.TranscriptPath), "{{projects}}"})
			break
		}
	}
	return providertest.RunPaths(t, d.Work, first...)
}

// recordedEvents renders evs, one line per event, normalized
// (providertest.RecordedEvents): no event carries the hook server's port,
// the CLI's pid or a duration (the recordings hold 0 for those), and the
// scripted model's ids (msg_scripted_N, toolu_scripted_N_M) are the same on
// every run.
func recordedEvents(evs []provider.Event, kinds map[provider.EventKind]string, paths [][2]string) string {
	return providertest.RecordedEvents(evs, kinds, paths)
}

// eventKindNames are the names of provider.EventKind's constants
// (providertest.EventKindNames).
func eventKindNames(t *testing.T) map[provider.EventKind]string {
	t.Helper()
	return providertest.EventKindNames(t, filepath.Join("..", "provider.go"))
}
