// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestIdle(t *testing.T) {
	idle := koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle}
	for _, c := range []struct {
		name string
		edit func(*koewire.Session)
		want bool
	}{
		{"idle", func(*koewire.Session) {}, true},
		{"working", func(s *koewire.Session) { s.Activity = koewire.SessionActivityWorking }, false},
		{"stopped", func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped }, false},
		{"starting", func(s *koewire.Session) { s.Status = koewire.SessionStatusStarting }, false},
		{"a permission", func(s *koewire.Session) { s.PendingPermission = &koewire.PendingPermission{Tool: "Bash"} }, false},
		{"folder trust", func(s *koewire.Session) { s.Activity = koewire.SessionActivityWaitingFolderTrust }, false},
		{"a held peer message", func(s *koewire.Session) { s.HoldingPeerMessage = true }, false},
	} {
		s := idle
		c.edit(&s)
		if got := session.Idle(s); got != c.want {
			t.Errorf("%s: Idle = %v", c.name, got)
		}
	}
}

func TestIsKoe(t *testing.T) {
	role := koewire.SessionRoleOrchestrator
	if !session.IsKoe(koewire.Session{IsOrchestrator: true}) || !session.IsKoe(koewire.Session{Role: &role}) || session.IsKoe(koewire.Session{}) {
		t.Fatal("IsKoe")
	}
}
