// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"fmt"
	"testing"
)

// The turns by prompt_id on their own: a new id opens a turn, the running
// one's id is a prompt it took, an ended one's is a late hook. A turn may
// open with no UserPromptSubmit and end with its Stop (Qwen Code 0.29.9:
// the turn a background subagent's task-notification opens,
// fakeqwen/recordings/subagent), or end with no Stop (a cancel), and
// neither swallows the next prompt. The ended ids are bounded.
func TestPromptTurns(t *testing.T) {
	var turns PromptTurns
	steps := []struct {
		do, id string
		want   PromptTurn
	}{
		{"prompt", "", TurnNew},
		{"prompt", "s#0", TurnNew},
		{"prompt", "s#0", TurnRunning},
		{"stop", "s#0", 0},
		{"prompt", "s#0", TurnEnded},
		// A turn the agent opened itself: its Stop ends its id.
		{"stop", "s#1", 0},
		{"prompt", "s#1", TurnEnded},
		// A turn ended with no Stop: the next prompt's new id ends it.
		{"prompt", "s#2", TurnNew},
		{"prompt", "s#3", TurnNew},
		{"prompt", "s#2", TurnEnded},
		{"prompt", "s#3", TurnRunning},
	}
	for i, st := range steps {
		switch st.do {
		case "prompt":
			if got := turns.Prompt(st.id); got != st.want {
				t.Fatalf("step %d: Prompt(%q) = %v, want %v", i, st.id, got, st.want)
			}
		case "stop":
			turns.Stopped(st.id)
		}
	}
	if turns.HasEnded("") || !turns.HasEnded("s#1") || turns.HasEnded("s#3") {
		t.Fatal("HasEnded does not say which turns ended")
	}
	for i := range EndedTurnsMax {
		turns.Stopped(fmt.Sprintf("x#%d", i))
	}
	if turns.HasEnded("s#0") || !turns.HasEnded("x#1") {
		t.Fatalf("the ended ids are not the last %d", EndedTurnsMax)
	}
}

// Once the engine cancels the running turn, a prompt of its id is only
// queued (the CLI's flush on the Escape), until the turn ends or another
// opens; a cancel not sent after all is undone.
func TestPromptTurnsQueuedOnACancel(t *testing.T) {
	var turns PromptTurns
	turns.Cancelling()
	if turns.Queued("") || turns.Queued("p#0") {
		t.Fatal("queued with no turn running")
	}
	turns.Prompt("p#0")
	if turns.Queued("p#0") {
		t.Fatal("queued with no cancel")
	}
	turns.Cancelling()()
	if turns.Queued("p#0") {
		t.Fatal("queued after a cancel undone")
	}
	turns.Cancelling()
	if !turns.Queued("p#0") || turns.Queued("p#1") {
		t.Fatal("the cancelled turn's id is not the only queued one")
	}
	turns.Stopped("p#0")
	if turns.Queued("p#0") {
		t.Fatal("queued after the turn ended")
	}
	turns.Prompt("p#1")
	turns.Cancelling()
	turns.Prompt("p#2")
	if turns.Queued("p#2") {
		t.Fatal("a new turn's id queued after the cancel of the one before")
	}
}
