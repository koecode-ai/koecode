// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// queuedCLI is the CLI testdata/queued was recorded with
// (session.TestRecordClaudeCancels, case queued).
var queuedCLI = agentkit.Version("2.1.352")

// The drop watch is armed on the prompt of the turn the CLI runs, not on one
// typed into a busy CLI, which queues it. The recording (CLI 2.1.352): a turn
// with no output yet, a prompt the engine typed while it ran, then the
// engine's Escape. The CLI does not drop the turn: its box shows the queued
// prompt, it takes that prompt into the running turn (UserPromptSubmit of the
// turn's prompt_id), ends the turn with its Interrupt, and runs the queued
// prompt as a turn of its own. The turn's one end is the Interrupt, and
// nothing is dropped.
func TestRecordedEscapeWithAQueuedPrompt(t *testing.T) {
	r := replayDir(t, filepath.Join("testdata", "queued"), queuedCLI, func(recordedEntry) bool { return true }, engineTypes)
	after := r.afterEscape()
	ends := ofKind(after, provider.EvTurnInterrupted)
	if len(ends) != 1 || ends[0].Dropped || ends[0].HookName != "Interrupt" {
		t.Fatalf("interrupted ends after the Escape: %+v", ends)
	}
	if n := len(ofKind(after, provider.EvProcessingFinished)); n != 1 {
		t.Fatalf("%d ends of turn after the Escape, want the queued prompt's own", n)
	}
}

// The CLI flushes the queued prompt into the turn the engine's Escape
// interrupts (a UserPromptSubmit of that turn's prompt_id, before its
// Interrupt) and then runs it as a turn of its own. The flush only queues the
// prompt: it gets no answer, and its own turn's hook takes the engine's
// record of it, with its message id and context.
func TestRecordedEscapeLeavesTheQueuedPromptToItsOwnTurn(t *testing.T) {
	const queued = "Also reply with the single word EXTRA."
	r := replayDir(t, filepath.Join("testdata", "queued"), queuedCLI, func(recordedEntry) bool { return true }, engineTypes, routed)
	after := r.afterEscape()
	if absorbed := ofKind(after, provider.EvPromptAbsorbed); len(absorbed) != 0 {
		t.Fatalf("prompts the interrupted turn took: %+v", absorbed)
	}
	var own []string
	for _, ev := range ofKind(after, provider.EvPromptSubmitted) {
		if ev.Text == queued {
			own = append(own, ev.MessageID)
		}
	}
	if !slices.Equal(own, []string{"M2"}) {
		t.Fatalf("the queued prompt's own turn names %q, want M2", own)
	}
	if took := r.host.taken(); len(took) != 2 || took[1] != queued {
		t.Fatalf("records taken: %q, want the queued prompt's by its own turn", took)
	}
	if n := len(ofKind(after, provider.EvTurnInterrupted)); n != 1 {
		t.Fatalf("%d interrupted ends after the Escape, want the Interrupt's", n)
	}
}

// The queued prompt drawn in the box again after the Interrupt, before
// its own turn's hook (a redraw the recording did not catch): no prompt is
// dropped. The engine's Escape armed the watch on the running turn's
// prompt, which the Interrupt keeps, and the queued prompt is never the
// one watched.
func TestRecordedEscapeWithAQueuedPromptRedrawn(t *testing.T) {
	src := filepath.Join("testdata", "queued")
	hooks, err := os.ReadFile(filepath.Join(src, "hooks.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	transcript, err := os.ReadFile(filepath.Join(src, "transcript.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(hooks)), "\n") {
		lines = append(lines, l)
		if strings.Contains(l, `"hook":"Interrupt"`) {
			lines = append(lines, `{"at_ms":2990,"hook":"(box)","body":{"box":"Also reply with the single word EXTRA."}}`)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hooks.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "transcript.jsonl"), transcript, 0o600); err != nil {
		t.Fatal(err)
	}
	r := replayDir(t, dir, queuedCLI, func(recordedEntry) bool { return true }, engineTypes)
	for _, ev := range ofKind(r.afterEscape(), provider.EvTurnInterrupted) {
		if ev.Dropped {
			t.Fatalf("a prompt dropped: %+v", ev)
		}
	}
}
