// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// harness is a manager whose Claude Code is fakeclaude playing sc.
type harness struct {
	m    *session.Manager
	cwd  string
	home string
	log  string
	// state is the manager's state directory; tmp a scratch directory.
	state string
	tmp   string
}

func newHarness(t *testing.T, sc script.Script) *harness {
	t.Helper()
	return newHarnessWith(t, sc, nil)
}

// newHarnessWith is newHarness with the manager's config adjusted by
// configure (when not nil) before it is created.
func newHarnessWith(t *testing.T, sc script.Script, configure func(*session.Config)) *harness {
	t.Helper()
	return newHarnessOn(t, fakeprovider.New(t, sc), configure)
}

// newHarnessOn is newHarnessWith on a fake the test set up.
func newHarnessOn(t *testing.T, fake *fakeprovider.Fake, configure func(*session.Config)) *harness {
	t.Helper()
	state, cwd := t.TempDir(), t.TempDir()
	cfg := session.Config{StateDir: state, Providers: fake.Providers(), Grace: 2 * time.Second}
	if configure != nil {
		configure(&cfg)
	}
	m, err := session.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	return &harness{m: m, cwd: cwd, home: fake.Home, log: fake.Log, state: state, tmp: fake.Dir}
}

func TestManagerSmoke(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("Hecho: {{prompt}}"),
			script.Stop(),
		},
	}}
	h := newHarness(t, sc)
	ctx := context.Background()
	client := connect(t, h.m)

	rec, err := h.m.Create(ctx, session.CreateRequest{Cwd: h.cwd, Name: "prueba"})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if id != strings.ToLower(id) || rec.AgentSessionID == "" || !running(h.m, id) {
		t.Fatalf("record = %+v", rec)
	}
	waitFor(t, client, ready(id))

	call(t, client, koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "hola"})
	seen := waitFor(t, client, waitingPermission("Bash"))
	if indexOf(seen, userDelivery("M1", koewire.ChatUserDeliveryReceived)) < 0 {
		t.Fatalf("prompt not received in %s", types(seen))
	}
	call(t, client, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: h.m.RequestID(id, ""), Decision: koewire.PermissionAnswerParamsDecisionAllow})
	seen = waitFor(t, client, finished)
	if !hasReply(seen, "Hecho: hola") || indexOf(seen, tool("Bash", koewire.ChatToolStateSucceeded)) < 0 {
		t.Fatalf("no reply or finished Bash in %s", types(seen))
	}

	if err := h.m.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	if running(h.m, id) {
		t.Fatal("still running after close")
	}
}

func TestSlowSubscriberIsCutOff(t *testing.T) {
	h := newHarness(t, script.Script{})
	sub := h.m.Subscribe(session.SubscribeOptions{Limit: 3})
	defer sub.Close()
	for i := 0; i < 5; i++ {
		h.m.Publish(session.Event{Topic: session.Topic{Kind: session.TopicEngine}, Frame: &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed("x")}})
	}
	if _, err := sub.Next(context.Background()); err != session.ErrSlowSubscriber {
		t.Fatalf("err = %v", err)
	}
}
