// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// sendMessage is a script step: Claude Code's SendMessage to to.
func sendMessage(to string) script.Step {
	return script.Step{Tool: &script.ToolCall{Name: "SendMessage", Input: map[string]any{"to": to, "message": "hola"}}}
}

// TestNativeAddressesAcrossEngines: two engines of the machine, with
// different state folders and tags, each with a session «Koe». Their Claude
// Code sessions are launched with their name qualified by the engine's tag.
// A session of A that writes with SendMessage to Koe, by any name or
// address, is denied and told to use send_message, whose quoting and
// limits SendMessage would skip; to B's Koe it is denied as no session of
// A. B never sees a hook nor a message, and a message that arrives by the
// native channel shows its sender's KoeCode name.
func TestNativeAddressesAcrossEngines(t *testing.T) {
	const tagA, tagB = "mac-1111", "mac-2222"
	koeA, koeB := "Koe@"+tagA, "Koe@"+tagB
	peerLine := map[string]any{"type": "user", "message": map[string]any{"role": "user",
		"content": "Another Claude session sent a message:\n<cross-session-message from-name=\"" + koeA + "\">¿qué tal?</cross-session-message>"}}
	scA := script.Script{Turns: [][]script.Step{{
		sendMessage("Koe"),
		sendMessage(koeB),
		sendMessage("koe@" + tagA),
		sendMessage("api"),
		sendMessage(koeA),
		{Transcript: peerLine},
		script.Say("hecho"),
		script.Stop(),
	}}}
	a := newHarnessWith(t, scA, func(c *session.Config) { c.EngineTag = tagA })
	b := newHarnessWith(t, script.Script{}, func(c *session.Config) { c.EngineTag = tagB })
	ctx := context.Background()

	start := func(h *harness, name string) string {
		t.Helper()
		client := connect(t, h.m)
		rec, err := h.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: name, Orchestrator: name == session.KoeName})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, client, ready(rec.ID()))
		return rec.ID()
	}
	start(b, "Koe")
	aKoeID := start(a, "Koe")
	client := connect(t, a.m)
	rec, err := a.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: "api"})
	if err != nil {
		t.Fatal(err)
	}
	api := rec.ID()
	waitFor(t, client, ready(api))

	aKoe, _ := a.m.Session(aKoeID)
	if got := a.m.NativeAddress(aKoe); got != koeA {
		t.Fatalf("A's Koe address = %q", got)
	}
	// NativeRecipient, what Koe's following reads: the session a
	// SendMessage the guard lets through reaches, none for one it denies.
	if got, ok := a.m.NativeRecipient(" " + koeA + " "); !ok || got.ID != aKoeID {
		t.Fatalf("NativeRecipient(%q) = %v, %v", koeA, got.ID, ok)
	}
	for _, to := range []string{"Koe", koeB, "koe@" + tagA, "@" + koeA, ""} {
		if got, ok := a.m.NativeRecipient(to); ok {
			t.Fatalf("NativeRecipient(%q) = %s", to, got.ID)
		}
	}
	call(t, client, koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: api, MessageID: "M1", Text: "escribe a Koe"})
	waitFor(t, client, finished)

	logA, _ := os.ReadFile(a.log)
	for _, want := range []string{"name " + koeA, "name api@" + tagA} {
		if !strings.Contains(string(logA), want) {
			t.Fatalf("A's log lacks %q:\n%s", want, logA)
		}
	}
	var denied []string
	for _, line := range strings.Split(string(logA), "\n") {
		if _, reason, ok := strings.Cut(line, "denied SendMessage: "); ok {
			denied = append(denied, reason)
		}
	}
	// «Koe», B's Koe, a wrong case of A's, the sender itself and A's Koe's
	// exact address: all denied, Koe's with the way to write to it.
	if len(denied) != 5 {
		t.Fatalf("denied %d SendMessage, want 5:\n%s", len(denied), logA)
	}
	for _, i := range []int{0, 2, 4} {
		if !strings.Contains(denied[i], `send_message (to: "Koe")`) || strings.Contains(denied[i], koeA) {
			t.Fatalf("denial %d of Koe: %s", i, denied[i])
		}
	}
	if !strings.Contains(denied[1], "not a session of this KoeCode engine") {
		t.Fatalf("denial of B's Koe: %s", denied[1])
	}
	if !strings.Contains(denied[3], "this session itself") {
		t.Fatalf("denial of itself: %s", denied[3])
	}

	// Nothing reaches B: no hook, no prompt, no peer item.
	logB, _ := os.ReadFile(b.log)
	for _, bad := range []string{"PreToolUse", "UserPromptSubmit", "hola"} {
		if strings.Contains(string(logB), bad) {
			t.Fatalf("B's log has %q:\n%s", bad, logB)
		}
	}
	for _, s := range b.m.Sessions() {
		page, err := b.m.ChatHistory(ctx, s.ID, "", "", 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			if it.Kind == koewire.ChatItemKindPeer || it.Kind == koewire.ChatItemKindUser {
				t.Fatalf("B's %s got %+v", s.Name, it)
			}
		}
	}

	// The native message names its sender by its KoeCode name.
	testutil.Eventually(t, "the peer item", 5*time.Second, func() bool {
		page, err := a.m.ChatHistory(ctx, api, "", "", 50)
		if err != nil {
			return false
		}
		for _, it := range page.Items {
			if it.Kind == koewire.ChatItemKindPeer && it.Peer != nil && it.Peer.SessionName != nil {
				if *it.Peer.SessionName != "Koe" {
					t.Fatalf("peer named %q", *it.Peer.SessionName)
				}
				return true
			}
		}
		return false
	})
}

// TestNativeAddressOtherAgents: only a Claude Code session has a native
// address; one not launched yet gets the one it would be launched with.
func TestNativeAddressOtherAgents(t *testing.T) {
	h := newHarnessWith(t, script.Script{}, func(c *session.Config) { c.EngineTag = "e-1" })
	codex := koewire.AgentProviderCodex
	s := koewire.Session{ID: "x", Name: "web", Provider: &codex}
	if got := h.m.NativeAddress(s); got != "" {
		t.Fatalf("Codex address = %q", got)
	}
	claude := koewire.Session{ID: "y", Name: "api"}
	if got := h.m.NativeAddress(claude); got != "api@e-1" {
		t.Fatalf("Claude Code address = %q", got)
	}
}

// TestKoeNativeSendMessageDenied: Koe's SendMessage to a session of its
// engine is denied, by its native address, by the address it had before
// the tag lost the engine id (Config.FormerEngineTags) or by its name, with
// the reason naming send_message, and nothing reaches the session; to
// anything else it is denied as any session's.
func TestKoeNativeSendMessageDenied(t *testing.T) {
	const tag, former = "mac", "mac-local-3333"
	sc := script.Script{Turns: [][]script.Step{{
		sendMessage("api@" + tag),
		sendMessage("api"),
		sendMessage("api@" + former),
		sendMessage("api@mac-4444"),
		script.Say("hecho"),
		script.Stop(),
	}}}
	h := newHarnessWith(t, sc, func(c *session.Config) { c.EngineTag, c.FormerEngineTags = tag, []string{former} })
	ctx := context.Background()
	client := connect(t, h.m)
	rec, err := h.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: "api"})
	if err != nil {
		t.Fatal(err)
	}
	api := rec.ID()
	waitFor(t, client, ready(api))
	koe, err := h.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Orchestrator: true})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, client, ready(koe.ID()))
	call(t, client, koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: koe.ID(), MessageID: "M1", Text: "dile a api que siga"})
	waitFor(t, client, finished)

	logData, _ := os.ReadFile(h.log)
	var denied []string
	for _, line := range strings.Split(string(logData), "\n") {
		if _, reason, ok := strings.Cut(line, "denied SendMessage: "); ok {
			denied = append(denied, reason)
		}
	}
	if len(denied) != 4 {
		t.Fatalf("denied %d SendMessage, want 4:\n%s", len(denied), logData)
	}
	for _, i := range []int{0, 1, 2} {
		if !strings.Contains(denied[i], "send_message") || !strings.Contains(denied[i], `(to: \"api\")`) && !strings.Contains(denied[i], `(to: "api")`) {
			t.Fatalf("Koe's denial %d does not name send_message for api: %s", i, denied[i])
		}
	}
	if !strings.Contains(denied[3], "not a session of this KoeCode engine") {
		t.Fatalf("denial of another engine's address: %s", denied[3])
	}
	page, err := h.m.ChatHistory(ctx, api, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if it.Kind == koewire.ChatItemKindPeer || it.Kind == koewire.ChatItemKindUser {
			t.Fatalf("api got %+v", it)
		}
	}
}

// Two running Claude Code sessions with the same name get different
// native addresses: the second one launched carries a piece of its id.
func TestNativeAddressesAreUnique(t *testing.T) {
	h := newHarnessWith(t, script.Script{}, func(c *session.Config) { c.EngineTag = "e-1" })
	ctx := context.Background()
	client := connect(t, h.m)
	var got []string
	for range 2 {
		rec, err := h.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: "api"})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, client, ready(rec.ID()))
		s, _ := h.m.Session(rec.ID())
		got = append(got, h.m.NativeAddress(s))
	}
	if got[0] != "api@e-1" || got[1] == got[0] || !strings.HasPrefix(got[1], "api-") || !strings.HasSuffix(got[1], "@e-1") {
		t.Fatalf("addresses %q", got)
	}
}

// subagentStart and subagentStop are the hooks Claude Code sends when the
// session launches a subagent and when it ends.
func subagentStart(id string) script.Step {
	return script.Hook("SubagentStart", "agent_id", id, "agent_type", "general-purpose")
}

func subagentStop(id string) script.Step { return script.Hook("SubagentStop", "agent_id", id) }

// deniedSendMessages are the reasons of the SendMessage calls the engine
// denied, in order, from the fake CLI's log.
func deniedSendMessages(t *testing.T, log string) []string {
	t.Helper()
	data, _ := os.ReadFile(log)
	var denied []string
	for _, line := range strings.Split(string(data), "\n") {
		if _, reason, ok := strings.Cut(line, "denied SendMessage: "); ok {
			denied = append(denied, reason)
		}
	}
	return denied
}

// A session writes with SendMessage to its own subagent, to correct it
// while it works, and again once it ended (SendMessage resumes it): both go
// through, since Claude Code delivers them inside the session. A subagent
// of another session, and an id of the same form the engine never saw
// start, are denied, each with its reason. Koe reaches its own subagents
// too. Each step is its own turn: the engine applies a hook's event after
// it answers it, and a turn's end comes after its events.
func TestSendMessageToOwnSubagent(t *testing.T) {
	const own, other, madeUp, koes = "a1111111111111111", "a2222222222222222", "a3333333333333333", "a4444444444444444"
	turn := func(when string, steps ...script.Step) script.PromptCase {
		return script.PromptCase{When: []string{when}, Steps: append(steps, script.Say("hecho"), script.Stop())}
	}
	sc := script.Script{Turns: [][]script.Step{{{PromptContains: []script.PromptCase{
		turn("worker-lanza", subagentStart(other)),
		turn("api-lanza", subagentStart(own)),
		// Running: the engine knows it from SubagentStart.
		turn("api-corrige", sendMessage(own), subagentStop(own)),
		// Ended: its card in the chat.
		turn("api-reanuda", sendMessage(own), sendMessage(other), sendMessage(madeUp)),
		turn("koe-lanza", subagentStart(koes)),
		turn("koe-corrige", sendMessage(koes)),
	}}}}}
	h := newHarnessWith(t, sc, func(c *session.Config) { c.EngineTag = "e-1" })
	ctx := context.Background()
	client := connect(t, h.m)
	create := func(req session.CreateRequest) string {
		t.Helper()
		req.Cwd = t.TempDir()
		rec, err := h.m.Create(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, client, ready(rec.ID()))
		return rec.ID()
	}
	n := 0
	send := func(session, text string) {
		t.Helper()
		n++
		call(t, client, koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: session, MessageID: fmt.Sprintf("M%d", n), Text: text})
		waitFor(t, client, finished)
	}
	worker, api := create(session.CreateRequest{Name: "worker"}), create(session.CreateRequest{Name: "api"})
	send(worker, "worker-lanza")
	send(api, "api-lanza")
	send(api, "api-corrige")
	if d := deniedSendMessages(t, h.log); len(d) != 0 {
		t.Fatalf("the SendMessage to the session's running subagent was denied: %q", d)
	}
	send(api, "api-reanuda")
	denied := deniedSendMessages(t, h.log)
	if len(denied) != 2 {
		t.Fatalf("denied %d SendMessage, want 2 (another session's subagent, a made-up id): %q", len(denied), denied)
	}
	if !strings.Contains(denied[0], "«"+other+"» is a subagent of the session «worker»") {
		t.Fatalf("denial of another session's subagent: %s", denied[0])
	}
	if !strings.Contains(denied[1], "«"+madeUp+"» is not a session of this KoeCode engine nor a subagent of this session") {
		t.Fatalf("denial of a made-up id: %s", denied[1])
	}

	koe := create(session.CreateRequest{Orchestrator: true})
	send(koe, "koe-lanza")
	send(koe, "koe-corrige")
	if d := deniedSendMessages(t, h.log); len(d) != 2 {
		t.Fatalf("Koe's SendMessage to its own subagent was denied: %q", d[2:])
	}
	page, err := h.m.ChatHistory(ctx, koe, "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	sent := false
	for _, it := range page.Items {
		if it.Tool != nil && it.Tool.Name == "SendMessage" && it.Tool.Input["to"] == koes {
			sent = true
		}
	}
	if !sent {
		t.Fatal("Koe's turn made no SendMessage to its subagent")
	}
}
