// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
)

// A creation repeated while the first one is between saving and publishing
// answers with a session the clients can already be given.
func TestCreateRepeatedWhileTheFirstIsPublished(t *testing.T) {
	ctx := context.Background()
	projectID, id := ids.UUID(), ids.UUID()
	root := t.TempDir()
	for _, tc := range []struct {
		name   string
		create func(m *session.Manager) (session.Record, error)
	}{
		{"project", func(m *session.Manager) (session.Record, error) {
			_, main, err := m.NewProject(ctx, session.NewProjectRequest{ID: projectID, Name: "Ejemplo", Root: root})
			return main, err
		}},
		{"session", func(m *session.Manager) (session.Record, error) {
			return m.Create(ctx, session.CreateRequest{ID: id, ProjectID: projectID, Cwd: root, NoStart: true})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m *session.Manager
			repeat := func() {
				rec, err := tc.create(m)
				if err != nil {
					t.Errorf("repeated: %v", err)
				} else if s, ok := m.Session(rec.ID()); !ok || s.ID != rec.ID() {
					t.Errorf("repeated: session %q is not in the table", rec.ID())
				}
			}
			saved, repeated := false, make(chan struct{})
			m = newStubManager(t, newStubProvider(), func(cfg *session.Config) {
				// Called once the session is saved, before it is published.
				cfg.RememberSession = func(string) {
					if saved {
						return
					}
					saved = true
					if m.Creating() {
						go func() { defer close(repeated); repeat() }()
						return
					}
					repeat()
					close(repeated)
				}
			})
			if _, err := tc.create(m); err != nil {
				t.Fatal(err)
			}
			if !saved {
				t.Fatal("the creation was not seen between saving and publishing")
			}
			<-repeated
			if n := len(m.Sessions()); n != 1 {
				t.Errorf("%d sessions, want 1", n)
			}
		})
	}
}
