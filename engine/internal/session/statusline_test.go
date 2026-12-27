// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestProviderStatusLineReachesTheChat: a status line of a provider with a
// server of its own (agentkit.ServerSession.StatusLine), here ACP's line
// for an agent that cannot resume its conversations, reaches the chat as
// an item with the text: the session's live state shows the lines whose
// Source is provider.StatusLineSource, and the helper is the one way the
// providers emit them.
func TestProviderStatusLineReachesTheChat(t *testing.T) {
	f := newAwaitingFixture(t, false)
	ss := agentkit.NewServerSession(provider.SessionConfig{SessionID: f.id}, nil, nil)
	line := acp.NoResumeText("Gemini")
	ss.StatusLine(line) // buffered (agentkit.EventBuffer): it is there
	f.emit(<-ss.Events())
	var got *koewire.ChatError
	testutil.Eventually(t, "the status line's item", 5*time.Second, func() bool {
		page, err := f.m.ChatHistory(context.Background(), f.id, "", "", 50)
		if err != nil {
			return false
		}
		for _, it := range page.Items {
			if it.Kind == koewire.ChatItemKindError && it.Error != nil {
				got = it.Error
				return true
			}
		}
		return false
	})
	if !reflect.DeepEqual(got.Message, line) {
		t.Fatalf("item %+v, want %+v", got.Message, line)
	}
}
