// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"errors"
	"sync"
	"testing"

	"koecode.ai/engine/internal/provider"
)

type readyEditor struct{}

func (readyEditor) PasteMode() (bool, bool)             { return true, true }
func (readyEditor) NotifyOutput(chan<- struct{}) func() { return func() {} }

func TestPasteEditorGuards(t *testing.T) {
	s, pty := typedSession(t)
	defer pty.End()
	s.Keyboard.Typing.BracketedPaste = true
	editor := PasteEditor{Terminal: readyEditor{}}
	if err := s.Keyboard.ClientTyped([]byte("draft"), pty.Write); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	busy := false
	send := func(p provider.Prompt, want error) {
		t.Helper()
		err := editor.Type(t.Context(), p, s, &mu, func() bool { return busy })
		if !errors.Is(err, want) || typed(pty) != "draft" {
			t.Fatalf("wrote %q, got %v, want %v", typed(pty), err, want)
		}
	}
	send(provider.Prompt{Text: "peer", NewTurn: true}, provider.ErrInputInUse)
	send(provider.Prompt{Text: provider.ClearCommand, ClearContext: true, DiscardDraft: true}, provider.ErrInputInUse)
	user := provider.Prompt{Text: "chat", BindDraft: func(string) { t.Fatal("bound a blocked paste") }}
	busy = true
	send(user, provider.ErrBusy)
	busy = false
	s.Requests.Asked(HookEvent{ToolName: "Bash"})
	send(user, provider.ErrBusy)
}
