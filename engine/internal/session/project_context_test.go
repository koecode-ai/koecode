// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// What SanitizeProjectContext drops, trims and cuts.
func TestSanitizeProjectContext(t *testing.T) {
	long := strings.Repeat("ñ", session.MaxProjectContext+5)
	for _, tc := range []struct {
		name, in string
		want     *string
	}{
		{"plain", "App de voz", ptr("App de voz")},
		{"trimmed", " \n\t App de voz.\n  ", ptr("App de voz.")},
		{"controls dropped", "a\x00b\x07c\x1b[0md\re\u200bf", ptr("abc[0mdef")},
		{"newline and tab kept", "uno\n\tdos", ptr("uno\n\tdos")},
		{"empty", "", nil},
		{"blank", " \n\t ", nil},
		{"only controls", "\x00\x01", nil},
		{"capped in characters", long, ptr(strings.Repeat("ñ", session.MaxProjectContext))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := session.SanitizeProjectContext(tc.in)
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("got %q, want none", *got)
			case tc.want != nil && (got == nil || *got != *tc.want):
				t.Fatalf("got %v, want %q", got, *tc.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

// SetProjectContext records author and time only for a real change,
// publishes it with a higher rev, clears with a blank text, answers
// ErrNotFound for an unknown project and survives a restart.
func TestSetProjectContext(t *testing.T) {
	dir := t.TempDir()
	now := time.UnixMilli(1_800_000_000_000)
	clock := func() time.Time { return now }
	m := newStubManager(t, newStubProvider(), func(c *session.Config) {
		c.StateDir = dir
		c.Now = clock
	})
	proj, err := m.CreateProject(koewire.Project{Name: "Uno", Color: "blue", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	sub := m.Subscribe(session.SubscribeOptions{})
	t.Cleanup(sub.Close)
	upserts := func() []koewire.Project {
		var out []koewire.Project
		for sub.Pending() > 0 {
			ev, _ := sub.Next(context.Background())
			if u, ok := ev.Frame.(*koewire.ProjectUpsert); ok {
				out = append(out, u.Project)
			}
		}
		return out
	}

	got, err := m.SetProjectContext(strings.ToUpper(proj.ID), "  App\x00 de voz\n", session.ContextAuthorUser, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Context == nil || *got.Context != "App de voz" || got.ContextUpdatedAt == nil || *got.ContextUpdatedAt != now.UnixMilli() ||
		got.ContextUpdatedBy == nil || *got.ContextUpdatedBy != "user" || got.ContextUpdatedBySession != nil || got.Rev <= proj.Rev {
		t.Fatalf("after the change %+v", got)
	}
	if up := upserts(); len(up) != 1 || up[0].Rev != got.Rev || *up[0].Context != "App de voz" {
		t.Fatalf("project.upsert %+v", up)
	}

	// The same text, once sanitized: nothing changes, nothing is published.
	now = now.Add(time.Minute)
	same, err := m.SetProjectContext(proj.ID, "App de voz \x01", session.ContextAuthorUser, "")
	if err != nil {
		t.Fatal(err)
	}
	if same.Rev != got.Rev || *same.ContextUpdatedAt != *got.ContextUpdatedAt {
		t.Fatalf("an unchanged text changed the project: %+v", same)
	}
	if up := upserts(); len(up) != 0 {
		t.Fatalf("an unchanged text was published: %+v", up)
	}

	if _, err := m.SetProjectContext("00000000-0000-4000-8000-000000000000", "x", session.ContextAuthorUser, ""); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("unknown project: %v", err)
	}

	// A restart keeps the text, its time and its author.
	restarted := reopen(t, m, dir, clock)
	if p, ok := restarted.Project(proj.ID); !ok || p.Context == nil || *p.Context != "App de voz" ||
		*p.ContextUpdatedAt != *got.ContextUpdatedAt || *p.ContextUpdatedBy != "user" {
		t.Fatalf("after a restart %+v", p)
	}

	// A blank text clears it.
	now = now.Add(time.Minute)
	cleared, err := restarted.SetProjectContext(proj.ID, " \n ", session.ContextAuthorUser, "")
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Context != nil || *cleared.ContextUpdatedAt != now.UnixMilli() {
		t.Fatalf("cleared %+v", cleared)
	}
	if p, _ := reopen(t, restarted, dir, clock).Project(proj.ID); p.Context != nil {
		t.Fatalf("cleared context after a restart: %q", *p.Context)
	}
}

// reopen shuts m down and opens a Manager on the same state.
func reopen(t *testing.T, m *session.Manager, dir string, clock func() time.Time) *session.Manager {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	return newStubManager(t, newStubProvider(), func(c *session.Config) {
		c.StateDir = dir
		c.Now = clock
	})
}

// EditProjectContext changes part of the context as stored and saves it as
// SetProjectContext does: sanitized, with its time and author, and one
// project.upsert. A refused edit changes nothing and publishes nothing.
func TestEditProjectContext(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	m := newStubManager(t, newStubProvider(), func(c *session.Config) {
		c.StateDir = t.TempDir()
		c.Now = func() time.Time { return now }
	})
	proj, err := m.CreateProject(koewire.Project{Name: "Uno", Color: "blue", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	session0 := "AAAAAAAA-0000-4000-8000-000000000001"
	set, err := m.SetProjectContext(proj.ID, "App de voz.\nMotor en Go.\nMotor abierto.", session.ContextAuthorUser, "")
	if err != nil {
		t.Fatal(err)
	}
	sub := m.Subscribe(session.SubscribeOptions{})
	t.Cleanup(sub.Close)
	upserts := func() int {
		n := 0
		for sub.Pending() > 0 {
			ev, _ := sub.Next(context.Background())
			if _, ok := ev.Frame.(*koewire.ProjectUpsert); ok {
				n++
			}
		}
		return n
	}

	now = now.Add(time.Minute)
	got, err := m.EditProjectContext(proj.ID, []textedit.Edit{{Old: "en Go", New: "en Go\x00, sin interfaz"}}, "session", session0)
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if *got.Context != "App de voz.\nMotor en Go, sin interfaz.\nMotor abierto." || *got.ContextUpdatedAt != now.UnixMilli() ||
		*got.ContextUpdatedBy != "session" || got.ContextUpdatedBySession == nil || *got.ContextUpdatedBySession != strings.ToLower(session0) ||
		got.Rev <= set.Rev {
		t.Fatalf("edited %+v", got)
	}
	if n := upserts(); n != 1 {
		t.Fatalf("%d project.upsert", n)
	}

	got, err = m.EditProjectContext(proj.ID, []textedit.Edit{{Old: "Motor", New: "El motor", ReplaceAll: true}, {Old: "App de voz.", New: "App de voz."}}, "orchestrator", "")
	if !errors.Is(err, textedit.ErrNoChange) {
		t.Fatalf("a refused second edit: %v", err)
	}
	got, err = m.EditProjectContext(proj.ID, []textedit.Edit{{Old: "Motor", New: "El motor", ReplaceAll: true}}, "orchestrator", "")
	if err != nil || !strings.Contains(*got.Context, "El motor abierto.") {
		t.Fatalf("replace all = %+v %v", got.Context, err)
	}
	upserts()

	stored := *got.Context
	refused := []struct {
		name string
		edit textedit.Edit
		err  error
	}{
		{"absent", textedit.Edit{Old: "Swift", New: "Go"}, textedit.ErrNotFound},
		{"repeated", textedit.Edit{Old: "motor", New: "engine"}, textedit.ErrNotUnique},
		{"empty old", textedit.Edit{Old: "", New: "x"}, textedit.ErrEmptyOld},
		{"too long", textedit.Edit{Old: "App", New: strings.Repeat("ñ", session.MaxProjectContext)}, textedit.ErrTooLarge},
		{"too many bytes", textedit.Edit{Old: "App", New: strings.Repeat("x", session.MaxProjectContext*utf8.UTFMax)}, textedit.ErrTooLarge},
	}
	for _, c := range refused {
		if _, err := m.EditProjectContext(proj.ID, []textedit.Edit{c.edit}, "orchestrator", ""); !errors.Is(err, c.err) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.err)
		}
	}
	if p, _ := m.Project(proj.ID); *p.Context != stored || p.Rev != got.Rev {
		t.Fatalf("a refused edit changed the project: %+v", p)
	}
	if n := upserts(); n != 0 {
		t.Fatalf("a refused edit published %d project.upsert", n)
	}

	// An edit that only adds what sanitizing removes changes nothing.
	if same, err := m.EditProjectContext(proj.ID, []textedit.Edit{{Old: "App", New: "App\x00"}}, "orchestrator", ""); err != nil || same.Rev != got.Rev {
		t.Fatalf("sanitized to the same text = %+v %v", same, err)
	}

	// A project without a context has nothing to edit; an unknown project
	// is not found.
	other, err := m.CreateProject(koewire.Project{Name: "Dos", Color: "blue", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.EditProjectContext(other.ID, []textedit.Edit{{Old: "x", New: "y"}}, "orchestrator", ""); !errors.Is(err, textedit.ErrNotFound) {
		t.Fatalf("no context: %v", err)
	}
	if _, err := m.EditProjectContext("00000000-0000-4000-8000-000000000000", []textedit.Edit{{Old: "x", New: "y"}}, "orchestrator", ""); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("unknown project: %v", err)
	}
}
