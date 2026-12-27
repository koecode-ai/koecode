// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// abbreviate keeps a text of exactly n characters whole, on one line, and
// cuts a longer one to n characters, «…» included.
func TestAbbreviateKeepsATextOfExactlyTheLimit(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"añb", 3, "añb"},
		{"a\nb", 3, "a b"},
		{"añbc", 3, "añ…"},
		{strings.Repeat("é", 200), 200, strings.Repeat("é", 200)},
		{strings.Repeat("é", 201), 200, strings.Repeat("é", 199) + "…"},
	} {
		if got := abbreviate(c.s, c.n); got != c.want {
			t.Errorf("abbreviate(%.12q, %d) = %.12q (%d characters), want %.12q", c.s, c.n, got, len([]rune(got)), c.want)
		}
	}
}

// A message between sessions prints whom it is from (or to) and its text:
// the history of a session that got queued messages showed «[peer]» alone.
func TestChatItemTextOfAPeerMessage(t *testing.T) {
	name := "cx"
	for _, c := range []struct {
		peer koewire.ChatPeer
		want string
	}{
		{koewire.ChatPeer{PeerKind: koewire.ChatPeerKindSession, SessionName: &name, Text: "uno"}, "from cx: uno"},
		{koewire.ChatPeer{PeerKind: koewire.ChatPeerKindSession, SessionName: &name, Text: "dos", Outgoing: true}, "to cx: dos"},
		{koewire.ChatPeer{PeerKind: koewire.ChatPeerKindKoe, Text: "tres"}, "from koe: tres"},
	} {
		peer := c.peer
		if got := chatItemText(koewire.ChatItem{Kind: koewire.ChatItemKindPeer, Peer: &peer}); got != c.want {
			t.Errorf("chatItemText(%+v) = %q, want %q", c.peer, got, c.want)
		}
	}
}
