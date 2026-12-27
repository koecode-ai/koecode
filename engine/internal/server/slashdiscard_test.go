// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// Slash commands an agent does not support, over KoeWire with the fake Codex and OpenCode.

import (
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	"koecode.ai/engine/internal/wire/koewire"
)

// userItem waits for the user item messageID of session id with delivery.
func (w *koewireWatch) userItem(t *testing.T, id, messageID string, delivery koewire.ChatUserDelivery) koewire.ChatItem {
	t.Helper()
	return w.item(t, id, "the prompt "+messageID+" "+string(delivery), func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindUser && it.ID == messageID && it.User != nil && it.User.Delivery == delivery
	})
}

// TestCodexSlashCommandUnsupported: a command Codex does not have
// ends with the line command_unsupported, its Text naming
// the agent and the command, and the prompt discarded; no turn starts.
// A
// path at the start of a prompt is not a command: it goes to the agent.
func TestCodexSlashCommandUnsupported(t *testing.T) {
	f, log := newCodexFixture(t, "")
	c := f.watchKoeWire(t)
	id := f.createProviderSession(t, c, koewire.AgentProviderCodex, "gpt-6-luna")

	c.send(t, id, "S1", "/review the last commit")
	line := c.item(t, id, "the command_unsupported line", func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindStatus && it.Status != nil && it.Status.Code == koewire.ChatStatusCodeCommandUnsupported
	})
	if line.Status.Message == nil || line.Status.Message.Code != "chat_command_unsupported" {
		t.Fatalf("status message %+v", line.Status.Message)
	}
	if got := line.Status.Message.Text; !strings.Contains(got, "/review") {
		t.Errorf("status text %q does not name the command", got)
	}
	c.userItem(t, id, "S1", koewire.ChatUserDeliveryDiscarded)
	c.idle(t, id)

	if n := len(cxRequests(t, log, "turn/start")); n != 0 {
		t.Fatalf("turn/start sent %d times for an unsupported command", n)
	}

	// A path is a prompt.
	c.send(t, id, "S2", "/tmp/notes.txt says what?")
	testutil.Eventually(t, "the path prompt sent as a turn", 10*time.Second, func() bool {
		return len(cxRequests(t, log, "turn/start")) == 1
	})
	c.userItem(t, id, "S2", koewire.ChatUserDeliveryDelivered)
	c.idle(t, id)
}

// TestOpenCodeSlashCommandUnsupported: OpenCode runs the commands of its
// list (GET /command) and refuses any other one without a turn.
func TestOpenCodeSlashCommandUnsupported(t *testing.T) {
	f := newOpenCodeFixture(t, "", nil)
	c := f.watchKoeWire(t)
	id := f.createProviderSession(t, c, koewire.AgentProviderOpencode, fakeprovider.Model)

	c.send(t, id, "S1", "/nosuchcommand now")
	line := c.item(t, id, "the command_unsupported line", func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindStatus && it.Status != nil && it.Status.Code == koewire.ChatStatusCodeCommandUnsupported
	})
	if line.Status.Message == nil || !strings.Contains(line.Status.Message.Text, "/nosuchcommand") {
		t.Fatalf("status message %+v", line.Status.Message)
	}
	c.userItem(t, id, "S1", koewire.ChatUserDeliveryDiscarded)
	c.idle(t, id)
}
