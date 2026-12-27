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
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestChatHistoryAgentError: a history read the agent fails (a
// Codex server answering thread/items/list with -32603) reaches the KoeWire
// client as chat.history's error, the way every other failure of it does
// (internal), not as an empty chat.
func TestChatHistoryAgentError(t *testing.T) {
	cx, log := fakeprovider.New(t, "", cxscript.EnvMode+"="+cxscript.ModeItemsFail)
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.Providers = append(cfg.Providers, cx)
	})
	c, _ := f.koewireWelcome(t)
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
	res := c.Call(koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: id})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInternal {
		t.Fatalf("chat.history %+v, want an internal error", res)
	}
	if n := len(cxscript.Requests(t, log, "thread/items/list")); n == 0 {
		t.Fatal("the history was not read from the server")
	}
}
