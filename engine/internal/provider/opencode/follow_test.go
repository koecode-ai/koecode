// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode_test

// A conversation the user starts in OpenCode's terminal (its /new, its
// «+») is the one the session follows from then on, through the engine's
// session API with the fake server and the fake TUI.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/termtest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The user leaves the session's conversation in the TUI for a new one and
// types in it: the session moves to that conversation (saved, so a restart
// resumes it), its chat shows the message as a new conversation's, the TUI
// that made it goes on, and a prompt by API goes to the conversation the
// TUI shows, never to the one it left.
func TestAttachNewConversationFollowed(t *testing.T) {
	attachLog := filepath.Join(t.TempDir(), "attach.jsonl")
	r := newEngineRig(t, "", script.EnvAttachLog+"="+attachLog, script.EnvEchoPrompts+"=1")
	ctx := testutil.Context(t, 30*time.Second)
	id := r.create(t, ctx)
	rec, _ := r.m.Store().Session(id)
	old := rec.AgentSessionID

	tm, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	a, dump, err := tm.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 100, Rows: 30, Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	termtest.ViewerOutput(t, a, dump, "fakeopencode: session "+old)

	const typed = "en la conversación nueva"
	for _, line := range []string{"/new", typed} {
		if err := a.Input([]byte(line + "\r")); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		rec, _ = r.m.Store().Session(id)
		if rec.AgentSessionID != old && rec.AgentSessionID != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the session never followed the conversation started in the TUI")
		}
		time.Sleep(10 * time.Millisecond)
	}
	moved := rec.AgentSessionID
	if ok, _ := r.posted(t, "/api/session/"+moved+"/prompt"); !ok {
		t.Fatal("the TUI's message never reached its new conversation")
	}
	r.wait(t, id, "idle after the TUI's message", idle)

	items := r.chat(t, ctx, id)
	if findUser(items, typed) == nil {
		t.Errorf("the chat lacks the message typed in the new conversation: %+v", items)
	}
	var started bool
	for _, it := range items {
		if it.Status != nil && it.Status.Code == koewire.ChatStatusCodeSessionStarted && it.Status.Text != nil && *it.Status.Text == provider.SourceClear {
			started = true
		}
	}
	if !started {
		t.Errorf("the chat does not show a new conversation: %+v", items)
	}

	// The TUI that made it is not ended nor started again.
	if ended(tm, 3*termtest.UnwatchedGrace) {
		t.Fatal("the TUI ended when the session followed it")
	}
	if n := len(script.ReadAttachLog(t, attachLog)); n != 1 {
		t.Errorf("attach started %d times, want 1", n)
	}

	// A prompt by API (the voice, another session) goes where the TUI is.
	r.prompt(t, ctx, id, "por API", "m-api")
	r.wait(t, id, "idle after a prompt by API", idle)
	var toNew, toOld bool
	for _, req := range script.ReadLog(t, r.log) {
		if req.Method != "POST" || !strings.Contains(string(req.Body), "por API") {
			continue
		}
		toNew = toNew || req.Path == "/api/session/"+moved+"/prompt"
		toOld = toOld || req.Path == "/api/session/"+old+"/prompt"
	}
	if !toNew || toOld {
		t.Errorf("the prompt by API went to the new conversation %v, to the old one %v", toNew, toOld)
	}
}
