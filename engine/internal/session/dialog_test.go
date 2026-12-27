// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// replScreen is the REPL with its input box, as the CLI draws it once a
// dialog closed (CLI 2.1.325 to 2.1.345: a rule, «❯ », a rule).
const replScreen = "\x1b[2J\x1b[H────────────────────────────────\r\n❯ \r\n────────────────────────────────\r\n  ? for shortcuts\r\n"

// fullscreenOffer is the CLI's offer of its fullscreen renderer, which it
// shows at its start, after SessionStart and in place of its input box.
const fullscreenOffer = "\r\n\x1b[1mTry the new fullscreen renderer?\x1b[22m\r\n\x1b[36m❯ 1. Yes\x1b[39m\r\n  2. Not now\r\n\r\n" +
	"\x1b[2mEnter to confirm · Esc to cancel\x1b[22m\r\n\x1b[3A"

// TestFirstUseDialogHoldsPrompt: the CLI shows a first-use dialog after
// SessionStart; a prompt sent then waits instead of answering the dialog,
// the session shows the wait (still starting: a dialog of its start), nothing
// is answered for the user, and once the user closes the dialog in the
// terminal the prompt is typed once.
func TestFirstUseDialogHoldsPrompt(t *testing.T) {
	sc := script.Script{
		Start: []script.Step{
			script.Hook("SessionStart", "source", "startup", "model", "fake-model"),
			script.Print(fullscreenOffer),
			{AwaitKey: true,
				Cases:   map[string][]script.Step{"\r": {script.Print(replScreen)}},
				Default: []script.Step{script.Print("unexpected key {{key}}\r\n")}},
		},
		Turns: [][]script.Step{{script.Say("Hecho: {{prompt}}"), script.Stop()}},
	}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	rec, err := h.m.Create(context.Background(), session.CreateRequest{Cwd: h.cwd, Name: "ciclo"})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()

	waitFor(t, c, func(e event) bool { return e.s != nil && e.s.ID == id && inDialog(e.s) })

	text := "hola tras el diálogo"
	// The session is still starting: the prompt waits in the engine, which
	// shows it once the agent takes it.
	send(t, c, id, text, "M1")
	time.Sleep(500 * time.Millisecond)
	log, _ := os.ReadFile(h.log)
	if bytes.Contains(log, []byte("key ")) || bytes.Contains(log, []byte("prompt ")) {
		t.Fatalf("something was typed into the dialog:\n%s", log)
	}
	if st, err := state(h.m, id); err != nil || !startupDialog(&st) {
		t.Fatalf("the wait is not visible as the start's dialog: %+v, %v", st, err)
	}

	// The user answers in the agent's terminal.
	agent, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	seen := waitFor(t, c, finished)
	if !hasReply(seen, "Hecho: "+text) {
		t.Fatalf("no reply in %s", types(seen))
	}
	// One user item, M1: received once typed, then delivered.
	others := count(seen, func(e event) bool { it := e.item(); return isUser(e) && it.ID != "M1" })
	if n := count(seen, userDelivery("M1", koewire.ChatUserDeliveryDelivered)); n != 1 || others != 0 {
		all := count(seen, isUser)
		t.Fatalf("prompt delivered %d times, %d user items in %s", n, all, types(seen))
	}
	if st, err := state(h.m, id); err != nil || inDialog(&st) {
		t.Fatalf("still waiting after the dialog closed: %+v, %v", st, err)
	}

	log, _ = os.ReadFile(h.log)
	if n := strings.Count(string(log), "key "); n != 1 || !strings.Contains(string(log), `key "\r"`) {
		t.Fatalf("the dialog got %d keys:\n%s", n, log)
	}
	if n := strings.Count(string(log), "prompt "); n != 1 {
		t.Fatalf("%d prompts typed:\n%s", n, log)
	}
	stored, _ := h.m.Store().Session(id)
	data, err := os.ReadFile(claudecode.TranscriptPath(h.home, h.cwd, stored.AgentSessionID))
	if err != nil {
		t.Fatal(err)
	}
	quoted, _ := json.Marshal(text)
	if n := bytes.Count(data, quoted); n != 1 {
		t.Fatalf("prompt %d times in transcript:\n%s", n, data)
	}
}

// startupDialog tells whether s waits for the user on a dialog of its
// agent's start: still starting, blocked by startup_dialog.
func startupDialog(s *koewire.Session) bool {
	w := s.WaitingFor
	return s.Status == koewire.SessionStatusStarting && s.State != nil && *s.State == koewire.SessionStateWaitingForUser &&
		w != nil && w.Reason != nil && *w.Reason == koewire.SessionBlockReasonStartupDialog
}

// TestPromptAfterStartWaitsForLateDialog: the CLI resumes, sends
// SessionStart, and draws its fullscreen renderer's offer a moment later, in
// place of its input box. A prompt sent as it starts (a device writing to a
// stopped session) typed then would answer the offer (its Enter chooses
// «Yes»). The session is starting until the CLI shows its input box: it waits
// for the user on the start's dialog, nothing is typed into it, and the
// prompt goes once the user answered in the terminal.
//
// Once answered, the CLI restarts its renderer: it draws its input box,
// and sends SessionStart (resume, the same conversation) again. The prompt
// typed into that box between the two is the CLI's still: that second
// SessionStart is no new conversation, so the turn goes on, and the prompt
// is never shown discarded (it was, when any SessionStart ended a turn the
// agent had not confirmed yet).
func TestPromptAfterStartWaitsForLateDialog(t *testing.T) {
	sc := script.Script{
		Start: []script.Step{
			script.Hook("SessionStart", "source", "resume", "model", "fake-model"),
			// The REPL mounts after the hook: the offer comes later.
			script.Sleep(300),
			script.Print(fullscreenOffer),
			{AwaitKey: true,
				Cases: map[string][]script.Step{"\r": {
					script.Print(replScreen),
					// The renderer restarts: the engine's prompt is typed
					// into the box before the CLI sends SessionStart again.
					script.AwaitPrompt(),
					script.Hook("SessionStart", "source", "resume", "model", "fake-model"),
					script.Print(replScreen),
				}},
				Default: []script.Step{script.Print("unexpected key {{key}}\r\n")}},
		},
		Turns: [][]script.Step{{script.Say("Hecho: {{prompt}}"), script.Stop()}},
	}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	rec, err := h.m.Create(context.Background(), session.CreateRequest{Cwd: h.cwd, Name: "ciclo"})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	text := "hola al reanudar"
	send(t, c, id, text, "M1")
	waitFor(t, c, func(e event) bool { return e.s != nil && e.s.ID == id && startupDialog(e.s) })
	time.Sleep(300 * time.Millisecond)
	log, _ := os.ReadFile(h.log)
	if bytes.Contains(log, []byte("key ")) || bytes.Contains(log, []byte("input held")) {
		t.Fatalf("something was typed into the offer:\n%s", log)
	}
	if st, err := state(h.m, id); err != nil || !startupDialog(&st) || st.Activity == koewire.SessionActivityWorking {
		t.Fatalf("the session is not waiting for the user on its start's dialog: %+v, %v", st, err)
	}

	agent, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	seen := waitFor(t, c, finished)
	if !hasReply(seen, "Hecho: "+text) {
		t.Fatalf("the turn ended with no reply: %s", types(seen))
	}
	if n := count(seen, userDelivery("M1", koewire.ChatUserDeliveryDiscarded)); n != 0 {
		t.Fatalf("the prompt the CLI took was shown discarded: %s", types(seen))
	}
	if n := count(seen, userDelivery("M1", koewire.ChatUserDeliveryDelivered)); n != 1 {
		t.Fatalf("prompt delivered %d times in %s", n, types(seen))
	}
	if st, err := state(h.m, id); err != nil || st.Activity != koewire.SessionActivityIdle {
		t.Fatalf("the session did not end its turn: %+v, %v", st, err)
	}
	log, _ = os.ReadFile(h.log)
	if n := strings.Count(string(log), "key "); n != 1 {
		t.Fatalf("the offer got %d keys:\n%s", n, log)
	}
	if n := strings.Count(string(log), "prompt "); n != 1 {
		t.Fatalf("%d prompts typed:\n%s", n, log)
	}
}
