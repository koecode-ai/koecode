// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/session"
)

// SetQueuedMessages publishes a session.patch with only the count, and
// only when it changes; none unsets it. A session replaced keeps it.
func TestSetQueuedMessages(t *testing.T) {
	m := newStubManager(t, newStubProvider(), nil)
	rec, err := m.Create(context.Background(), session.CreateRequest{Name: "Motor", Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	next := patches(t, m, id)
	if !m.SetQueuedMessages(id, 3) {
		t.Fatal("the first count published nothing")
	}
	if got := next(); len(got) != 1 || got[0].Changes.QueuedMessages == nil || *got[0].Changes.QueuedMessages != 3 || len(got[0].Unset) != 0 {
		t.Fatalf("patches %+v, want one with the count", got)
	}
	if m.SetQueuedMessages(id, 3) {
		t.Fatal("the same count published again")
	}
	replacing, _ := m.Session(id)
	replacing.QueuedMessages = nil // as recordSession builds it
	m.ReplaceSession(replacing)
	if s, _ := m.Session(id); s.QueuedMessages == nil || *s.QueuedMessages != 3 {
		t.Fatalf("the replaced session lost its count: %v", s.QueuedMessages)
	}
	next()
	if !m.SetQueuedMessages(id, 0) {
		t.Fatal("none published nothing")
	}
	got := next()
	if len(got) != 1 || len(got[0].Unset) != 1 || got[0].Unset[0] != "queued_messages" {
		t.Fatalf("patches %+v, want queued_messages unset", got)
	}
	if s, _ := m.Session(id); s.QueuedMessages != nil {
		t.Fatalf("count %v, want none", *s.QueuedMessages)
	}
}
