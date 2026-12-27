// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Slash commands and a cancelled prompt of an ACP agent on a whole engine:
// fakeacp, as gemini, announces its commands with
// available_commands_update; one it did not announce is refused without a
// turn, one it did goes to it; a turn cancelled before any output keeps
// its prompt delivered, since the agent got it in session/prompt.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/testutil"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	fcscript "koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// chatOf is session id's chat as c gets it from chat.history.
func chatOf(t *testing.T, c *testclient.KoeWire, id string) []koewire.ChatItem {
	t.Helper()
	return rpctest.Decode[koewire.ChatHistoryResult](t, c.Call(koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: id})).Items
}

// userDelivery is the delivery of the user item messageID ("" when the
// chat has none).
func userDelivery(items []koewire.ChatItem, messageID string) koewire.ChatUserDelivery {
	i := slices.IndexFunc(items, func(it koewire.ChatItem) bool { return it.ID == messageID && it.User != nil })
	if i < 0 {
		return ""
	}
	return items[i].User.Delivery
}

// TestServeSlashAndCancelACP.
func TestServeSlashAndCancelACP(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	commands := json.RawMessage(`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"web","description":"Search the web"}]}`)
	path := newAgentPath(t)
	path.install(t, "gemini", fakeacp.Script{Turns: []fakeacp.Turn{
		{When: "list", Steps: []fakeacp.Step{{Update: commands}, {Text: "listed"}}},
		{When: "hold", Steps: []fakeacp.Step{{WaitCancel: true}}},
		{When: "/web", Steps: []fakeacp.Step{{Text: "web ran"}}},
	}})
	r := startServeAt(t, t.TempDir(), t.TempDir(), fcscript.Script{}, path.hooks)
	c := r.dialKoeWire(t)
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("gemini-s"), Agent: ptrTo("gemini")})
	waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })

	// The agent announces its commands in a turn of its own, before the
	// next one: the update comes before that turn's answer, so once the
	// session is idle again the engine has the list. (A cancel sent while
	// the agent has not yet played a turn's first step skips that step.)
	sendPrompt(t, c, s.ID, "M0", "list your commands")
	testutil.Eventually(t, "the listing turn's answer", 10*time.Second, func() bool {
		return slices.ContainsFunc(chatOf(t, c, s.ID), func(it koewire.ChatItem) bool {
			return it.Assistant != nil && it.Assistant.Text == "listed"
		})
	})
	waitIdle(t, r, s.ID, "the commands announced")

	// A turn cancelled with no output: the prompt stays delivered.
	sendPrompt(t, c, s.ID, "M1", "hold on")
	waitShow(t, r, s.ID, "working", func(x koewire.Session) bool { return x.Activity == koewire.SessionActivityWorking })
	if res := c.Call(koewire.MethodSessionCancel, &koewire.SessionCancelParams{SessionID: s.ID}); res.Error != nil {
		t.Fatalf("session.cancel: %+v", res.Error)
	}
	waitIdle(t, r, s.ID, "the cancelled turn over")
	testutil.Eventually(t, "the cancelled line", 10*time.Second, func() bool {
		return slices.ContainsFunc(chatOf(t, c, s.ID), func(it koewire.ChatItem) bool {
			return it.Status != nil && it.Status.Code == koewire.ChatStatusCodeCancelled
		})
	})
	time.Sleep(300 * time.Millisecond)
	if d := userDelivery(chatOf(t, c, s.ID), "M1"); d != koewire.ChatUserDeliveryDelivered {
		t.Fatalf("cancelled prompt %q, want delivered", d)
	}

	// A command the agent did not announce: refused, discarded, no turn.
	sendPrompt(t, c, s.ID, "M2", "/nope now")
	testutil.Eventually(t, "the command_unsupported line", 10*time.Second, func() bool {
		return slices.ContainsFunc(chatOf(t, c, s.ID), func(it koewire.ChatItem) bool {
			return it.Status != nil && it.Status.Code == koewire.ChatStatusCodeCommandUnsupported &&
				it.Status.Message != nil && strings.Contains(it.Status.Message.Text, "/nope")
		})
	})
	if d := userDelivery(chatOf(t, c, s.ID), "M2"); d != koewire.ChatUserDeliveryDiscarded {
		t.Fatalf("unsupported command %q, want discarded", d)
	}
	waitIdle(t, r, s.ID, "idle after the refused command")

	// One it announced goes to it.
	sendPrompt(t, c, s.ID, "M3", "/web cats")
	testutil.Eventually(t, "the command's answer", 20*time.Second, func() bool {
		return slices.ContainsFunc(chatOf(t, c, s.ID), func(it koewire.ChatItem) bool {
			return it.Assistant != nil && it.Assistant.Text == "web ran"
		})
	})
	waitIdle(t, r, s.ID, "the command's turn over")
}
