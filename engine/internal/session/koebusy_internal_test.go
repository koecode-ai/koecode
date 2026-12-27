// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's agent may change only while Koe is stopped or idle: a turn, a
// start, and any wait for the user (a permission, a question, a dialog,
// the folder's trust) refuse it.
func TestKoeBusyReason(t *testing.T) {
	idle := koewire.Session{Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle}
	with := func(f func(*koewire.Session)) koewire.Session { s := idle; f(&s); return s }
	cases := map[string]struct {
		s    koewire.Session
		busy bool
	}{
		"idle": {idle, false},
		"stopped": {with(func(s *koewire.Session) {
			s.Status = koewire.SessionStatusStopped
			s.Activity = koewire.SessionActivityWorking
		}), false},
		"starting":   {with(func(s *koewire.Session) { s.Status = koewire.SessionStatusStarting }), true},
		"working":    {with(func(s *koewire.Session) { s.Activity = koewire.SessionActivityWorking }), true},
		"permission": {with(func(s *koewire.Session) { s.Activity = koewire.SessionActivityWaitingPermission }), true},
		"question": {with(func(s *koewire.Session) {
			s.PendingPermission = &koewire.PendingPermission{Question: &koewire.Question{}}
		}), true},
		"dialog": {with(func(s *koewire.Session) { s.Activity = koewire.SessionActivityWaitingDialog }), true},
		"trust":  {with(func(s *koewire.Session) { s.Activity = koewire.SessionActivityWaitingFolderTrust }), true},
	}
	for name, c := range cases {
		if got := koeBusyReason(c.s) != ""; got != c.busy {
			t.Errorf("%s: busy %v, want %v", name, got, c.busy)
		}
	}
}
