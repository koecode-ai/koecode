// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// Script is a turn the battery of CheckReplies has a provider's fake agent
// play when the session gets its next prompt.
type Script string

// The scripts of CheckReplies.
const (
	// ScriptChunked: the agent writes ChunkedReply in MinChunks chunks or
	// more and ends the reply and the turn.
	ScriptChunked Script = "chunked"
	// ScriptToolBetween: the agent writes ToolBetween[0], uses a tool,
	// writes ToolBetween[1] and ends the turn.
	ScriptToolBetween Script = "tool-between"
	// ScriptCut: the agent writes part of a reply and waits; the battery
	// cancels the turn.
	ScriptCut Script = "cut"
)

// ChunkedReply is the reply of ScriptChunked: several sentences, as a
// spoken answer has.
const ChunkedReply = "First sentence. Second sentence. Third sentence."

// MinChunks is the fewest chunks ScriptChunked sends its reply in.
const MinChunks = 5

// ToolBetween are the two replies of ScriptToolBetween, in order.
var ToolBetween = [2]string{"Let me look at the project first.", "The project has one file."}

// Replies is how CheckReplies drives a provider's sessions.
type Replies struct {
	// Open is a session, ready for a prompt, whose agent plays script on
	// the next one. A provider without a script for it skips the test
	// (t.Skip) and says why.
	Open func(t *testing.T, script Script) provider.Session
	// Sent returns once the agent of s, playing ScriptCut, has sent the
	// part of the reply it sends before it waits; it returns the text of
	// that part ("" when the agent sends nothing before the cut).
	Sent func(t *testing.T, s provider.Session) string
	// CutDelivers: the agent hands the part of a cut reply to the
	// session (the engine assembles it from the stream), so it must come
	// exactly once; otherwise it may not come at all.
	CutDelivers bool
}

// replyWait bounds every wait of the battery.
const replyWait = 15 * time.Second

// CheckReplies checks that every reply of the agent reaches the session
// once and whole, before the turn ends, with the id the history gives it:
// a reply sent in chunks comes as one EvResponse with all its text; a
// text, a tool and another text are two replies in order; the part of a
// cut reply comes at most once (exactly once when the agent delivers it),
// before the turn ends, and the cut turn ends as interrupted
// (EvTurnInterrupted), the agent's own signal, apart from a finished one.
// CheckContract checks the rest of the contract.
func CheckReplies(t *testing.T, r Replies) {
	t.Run(string(ScriptChunked), func(t *testing.T) {
		s := r.Open(t, ScriptChunked)
		got := turnReplies(t, s, provider.EvProcessingFinished, nil)
		checkReplies(t, s, got, []string{ChunkedReply}, true)
	})
	t.Run(string(ScriptToolBetween), func(t *testing.T) {
		s := r.Open(t, ScriptToolBetween)
		got := turnReplies(t, s, provider.EvProcessingFinished, nil)
		checkReplies(t, s, got, ToolBetween[:], true)
	})
	t.Run(string(ScriptCut), func(t *testing.T) {
		s := r.Open(t, ScriptCut)
		var sent string
		got := turnReplies(t, s, provider.EvTurnInterrupted, func() {
			sent = r.Sent(t, s)
			if err := s.Cancel(testutil.Context(t, replyWait)); err != nil {
				t.Fatalf("Cancel: %v", err)
			}
		})
		switch {
		case len(got) > 1:
			t.Fatalf("the cut reply came %d times: %q", len(got), texts(got))
		case r.CutDelivers && len(got) == 0:
			t.Fatalf("the cut reply never came (%q sent)", sent)
		case len(got) == 1 && !strings.HasPrefix(got[0].Text, strings.TrimSpace(sent)):
			t.Errorf("cut reply %q, want what was sent, %q", got[0].Text, sent)
		}
		if len(got) == 1 {
			// An agent may keep no record of a reply cut short (Codex
			// does not): only one it keeps must match.
			checkReplies(t, s, got, []string{got[0].Text}, false)
		}
	})
}

// turnReplies sends a prompt, runs during (when not nil) once the turn has
// started, and returns the EvResponse events up to the turn's end (the
// first event of kind end). A reply that comes again after the end fails
// the test.
func turnReplies(t *testing.T, s provider.Session, end provider.EventKind, during func()) []provider.Event {
	t.Helper()
	l := NewEventLog(t, replyWait)
	l.Follow(s)
	if err := s.SendPrompt(testutil.Context(t, replyWait), provider.Prompt{Text: "Answer in three sentences.", MessageID: "reply-prompt"}); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if during != nil {
		l.Next(provider.EvProcessingStarted)
		during()
	}
	l.Next(end)
	got := l.Since(0, provider.EvResponse)
	// A reply that comes after the turn's end, a second time, is the
	// partial text shown and then changed.
	time.Sleep(200 * time.Millisecond)
	l.mu.Lock()
	late := append([]provider.Event(nil), l.events[l.seen:]...)
	l.mu.Unlock()
	for _, ev := range late {
		if ev.Kind != provider.EvResponse {
			continue
		}
		for _, g := range got {
			if g.ID == ev.ID {
				t.Errorf("reply %s came again after the turn: %q, then %q", ev.ID, g.Text, ev.Text)
			}
		}
	}
	return got
}

// checkReplies checks got are the replies want, in order, each with an
// id of its own that the history gives the same text; with kept false,
// a reply the history does not have passes.
func checkReplies(t *testing.T, s provider.Session, got []provider.Event, want []string, kept bool) {
	t.Helper()
	if strings.Join(texts(got), "|") != strings.Join(want, "|") {
		t.Fatalf("replies %q, want %q", texts(got), want)
	}
	items, err := s.History(testutil.Context(t, replyWait))
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	history := map[string]string{}
	for _, it := range items {
		if it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil {
			history[it.ID] = it.Assistant.Text
		}
	}
	seen := map[string]bool{}
	for _, ev := range got {
		if ev.ID == "" || seen[ev.ID] {
			t.Errorf("reply %q has id %q, not one of its own", ev.Text, ev.ID)
			continue
		}
		seen[ev.ID] = true
		if h, ok := history[ev.ID]; (kept || ok) && (!ok || strings.TrimSpace(h) != strings.TrimSpace(ev.Text)) {
			t.Errorf("reply %s %q; the history has %q (found %v)", ev.ID, ev.Text, h, ok)
		}
	}
}

func texts(evs []provider.Event) []string {
	out := make([]string, len(evs))
	for i, ev := range evs {
		out[i] = ev.Text
	}
	return out
}

// Chunks splits text into n chunks or more, as an agent streams it: at
// word ends, the last chunk taking what is left.
func Chunks(text string, n int) []string {
	words := strings.SplitAfter(text, " ")
	if len(words) < n {
		n = len(words)
	}
	per := len(words) / n
	var out []string
	for len(words) > 0 {
		k := min(per, len(words))
		if len(out) == n-1 {
			k = len(words)
		}
		out = append(out, strings.Join(words[:k], ""))
		words = words[k:]
	}
	return out
}

// WholeReply checks the turn that began at index from (Driver.Turn) gave
// one reply, want, whole, under an id the history gives the same text: a
// real agent's reply streamed in chunks.
func (d *Driver) WholeReply(from int, want string) {
	d.T.Helper()
	got := d.Since(from, provider.EvResponse)
	if len(got) != 1 {
		d.T.Fatalf("%d replies %q, want one: %s", len(got), texts(got), d.Kinds())
	}
	checkReplies(d.T, d.S, got, []string{want}, true)
}
