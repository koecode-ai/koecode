// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	ocprovider "koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// listedUsage is the usage session.list gives c for session id.
func listedUsage(t *testing.T, c *testclient.KoeWire, id string) *koewire.SessionUsage {
	t.Helper()
	res, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range res.Sessions {
		if s.ID == id {
			return s.Usage
		}
	}
	t.Fatalf("session %s not listed", id)
	return nil
}

// TestSessionUsageCodex: a Codex turn's thread/tokenUsage/updated reaches
// the session's usage (input without the
// cached tokens, the cache apart, the model's window and what is in it),
// never for one without it, and session.clear starts it again.
func TestSessionUsageCodex(t *testing.T) {
	cx, _ := fakeprovider.New(t, "text")
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.Providers = append(cfg.Providers, cx)
	})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	proj := koewireCreateProject(t, c, f.cwd)
	kind := koewire.AgentProviderCodex
	created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &kind}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	testutil.Eventually(t, "the Codex session running", 15*time.Second, func() bool {
		x, ok := f.m.Session(id)
		return ok && x.Status == koewire.SessionStatusRunning && x.AgentSessionID != nil
	})
	if created.Session.Usage != nil {
		t.Errorf("usage before any message: %+v", created.Session.Usage)
	}
	if r := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "m-1", Text: "hello"}); r.Error != nil {
		t.Fatalf("session.send: %+v", r.Error)
	}
	var u *koewire.SessionUsage
	testutil.Eventually(t, "the usage", 15*time.Second, func() bool {
		u = listedUsage(t, c, id)
		return u != nil && u.OutputTokens != nil
	})
	// The recording's call (the scripted model's): 1200 input tokens,
	// none read from or written to the cache; 30 output. Its window is not
	// passed on, nor any share of it: Codex does not tell when it compacts.
	if u.InputTokens == nil || *u.InputTokens != 1200 || *u.OutputTokens != 30 || u.CacheReadTokens == nil || *u.CacheReadTokens != 0 ||
		u.CacheWriteTokens == nil || *u.CacheWriteTokens != 0 || u.CompactionWindowUsedPercent != nil ||
		u.ContextTokens == nil || *u.ContextTokens != 1230 || u.Cost != nil {
		t.Errorf("usage %+v", u)
	}

	if r := c.Call(koewire.MethodSessionClear, &koewire.SessionClearParams{SessionID: id}); r.Error != nil {
		t.Fatalf("session.clear: %+v", r.Error)
	}
	testutil.Eventually(t, "the usage gone after clear", 15*time.Second, func() bool { return listedUsage(t, c, id) == nil })
}

// usageLine is an assistant line of the transcript with its message's
// usage, as the CLI writes it.
func usageLine(msgID, text string, in, out, read, write int) script.Step {
	return script.Step{Transcript: map[string]any{"type": "assistant", "message": map[string]any{
		"id": msgID, "role": "assistant", "model": "claude-test",
		"content": []any{map[string]any{"type": "text", "text": text}},
		"usage": map[string]any{"input_tokens": in, "output_tokens": out, "cache_read_input_tokens": read,
			"cache_creation": map[string]any{"ephemeral_5m_input_tokens": write, "ephemeral_1h_input_tokens": 0}},
	}}}
}

// TestSessionUsageClaude: the usage of Claude Code's transcript adds up
// per message, a message the CLI wrote over two lines counting once, with
// the model of the last one.
func TestSessionUsageClaude(t *testing.T) {
	turn := []script.Step{
		usageLine("msg_1", "one", 3, 5, 7, 11),
		usageLine("msg_1", "two", 3, 5, 7, 11),
		usageLine("msg_2", "three", 1, 2, 4, 0),
		script.Stop(),
	}
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{turn}})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	proj := koewireCreateProject(t, c, f.cwd)
	created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	testutil.Eventually(t, "the Claude session running", 30*time.Second, func() bool {
		x, ok := f.m.Session(id)
		return ok && x.Status == koewire.SessionStatusRunning && x.Activity == koewire.SessionActivityIdle
	})
	if r := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "m-1", Text: "hello"}); r.Error != nil {
		t.Fatalf("session.send: %+v", r.Error)
	}
	var u *koewire.SessionUsage
	testutil.Eventually(t, "both messages' usage", 30*time.Second, func() bool {
		u = listedUsage(t, c, id)
		return u != nil && u.InputTokens != nil && *u.InputTokens >= 4
	})
	if *u.InputTokens != 4 || *u.OutputTokens != 7 || *u.CacheReadTokens != 11 || *u.CacheWriteTokens != 11 ||
		u.Model == nil || *u.Model != "claude-test" || u.CompactionWindowUsedPercent != nil || u.Cost != nil {
		t.Errorf("usage %+v", u)
	}
}

// TestSessionUsageOpenCode: the tokens of an OpenCode reply (its
// message.updated once completed) reach the session's usage with the
// reply's model.
func TestSessionUsageOpenCode(t *testing.T) {
	f := newOpenCodeFixture(t, "text", nil)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	w := f.watchKoeWire(t)
	id := f.createProviderSession(t, w, koewire.AgentProviderOpencode, ocprovider.Model)
	if u := listedUsage(t, c, id); u != nil {
		t.Errorf("usage before any message: %+v", u)
	}
	if r := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "m-1", Text: "Say hello."}); r.Error != nil {
		t.Fatalf("session.send: %+v", r.Error)
	}
	var u *koewire.SessionUsage
	testutil.Eventually(t, "the usage", 15*time.Second, func() bool {
		u = listedUsage(t, c, id)
		return u != nil && u.OutputTokens != nil
	})
	// The recording's reply: 1200 input tokens, 30 output, no cache.
	if u.InputTokens == nil || *u.InputTokens != 1200 || *u.OutputTokens != 30 || u.CacheReadTokens == nil || *u.CacheReadTokens != 0 ||
		u.CacheWriteTokens == nil || *u.CacheWriteTokens != 0 || u.Model == nil || *u.Model != ocprovider.Model ||
		u.ContextTokens != nil || u.CompactionWindowUsedPercent != nil || u.Cost != nil {
		t.Errorf("usage %+v", u)
	}
}
