// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// patches collects the session.patch frames of a session.
func patches(t *testing.T, m *session.Manager, id string) func() []*koewire.SessionPatch {
	t.Helper()
	sub := m.Subscribe(session.SubscribeOptions{SessionID: id})
	t.Cleanup(sub.Close)
	return func() []*koewire.SessionPatch {
		var out []*koewire.SessionPatch
		for sub.Pending() > 0 {
			ev, err := sub.Next(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if p, ok := ev.Frame.(*koewire.SessionPatch); ok {
				out = append(out, p)
			}
		}
		return out
	}
}

// A change of one field is a patch with only that field and
// rev + 1; a field that empties goes in unset; a change without effect
// publishes nothing.
func TestSessionPatch(t *testing.T) {
	f := newAwaitingFixture(t, false)
	next := patches(t, f.m, f.id)
	before, _ := f.m.Session(f.id)

	// One field: the agent holds a peer message; the same again changes
	// nothing; then the wait ends.
	f.emit(provider.Event{Kind: provider.EvPeerMessageHeld, Held: true})
	f.emit(provider.Event{Kind: provider.EvPeerMessageHeld, Held: true})
	f.emit(provider.Event{Kind: provider.EvPeerMessageHeld})
	var got []*koewire.SessionPatch
	testutil.Eventually(t, "held, then released", 10*time.Second, func() bool {
		got = append(got, next()...)
		return len(got) >= 2
	})
	if len(got) != 2 {
		t.Fatalf("%d patches: %+v", len(got), got)
	}
	// The hold comes with the state it gives (the classifier's, in the
	// same patch) and the wait's date; its end with the state back and
	// the wait unset.
	for i, p := range got {
		held := i == 0
		want := koewire.SessionChanges{HoldingPeerMessage: new(held), State: new(koewire.SessionStateIdle)}
		var unset []string
		if held {
			want.State = new(koewire.SessionStateWaitingForUser)
			want.WaitingFor = &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalProtocol}
			want.WaitingSince = p.Changes.WaitingSince
			// A permission is the user's, routed in the same patch.
			want.AttentionRoute = new(koewire.QuestionRouteUser)
			want.AttentionRoutedAt = p.Changes.AttentionRoutedAt
			if p.Changes.WaitingSince == nil || p.Changes.AttentionRoutedAt == nil {
				t.Fatalf("patch %d without waiting_since: %+v", i, p)
			}
		} else {
			unset = []string{"waiting_for", "waiting_since", "attention_route", "attention_routed_at"}
		}
		if p.SessionID != f.id || p.Rev != before.Rev+int64(i)+1 || !slices.Equal(p.Unset, unset) ||
			!reflect.DeepEqual(p.Changes, want) {
			t.Fatalf("patch %d %+v", i, p)
		}
	}

	// Without effect: nothing.
	if changed, err := f.m.DismissAwaitingReply(f.id); err != nil || changed {
		t.Fatalf("dismiss: %v %v", changed, err)
	}
	if got := next(); len(got) != 0 {
		t.Fatalf("patches without a change: %+v", got)
	}

	// A field that empties goes in unset: a tool runs, then ends.
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvToolStarted, Tool: "Read", ToolUseID: "t1"})
	f.emit(provider.Event{Kind: provider.EvToolFinished, Tool: "Read", ToolUseID: "t1", Success: true})
	var all []*koewire.SessionPatch
	testutil.Eventually(t, "current_tool unset", 10*time.Second, func() bool {
		all = append(all, next()...)
		n := len(all)
		return n > 0 && slices.Contains(all[n-1].Unset, "current_tool")
	})
	n := len(all)
	if n < 3 {
		t.Fatalf("patches %+v", all)
	}
	tool, end := all[n-2], all[n-1]
	if tool.Changes.CurrentTool == nil || *tool.Changes.CurrentTool != "Read" {
		t.Fatalf("tool patch %+v", tool)
	}
	if !slices.Equal(end.Unset, []string{"current_tool"}) || !reflect.DeepEqual(end.Changes, koewire.SessionChanges{}) || end.Rev != tool.Rev+1 {
		t.Fatalf("end patch %+v (after rev %d)", end, tool.Rev)
	}
	for i := 1; i < n; i++ {
		if all[i].Rev != all[i-1].Rev+1 {
			t.Fatalf("revs %d then %d", all[i-1].Rev, all[i].Rev)
		}
	}
	if s, _ := f.m.Session(f.id); s.Rev != end.Rev || s.CurrentTool != nil {
		t.Fatalf("session rev %d, current_tool %v", s.Rev, s.CurrentTool)
	}
}

// Sessions are published whole when created and removed when deleted;
// projects likewise, and UpdateProject publishes only real changes.
func TestSessionAndProjectUpsertRemoved(t *testing.T) {
	p := newStubProvider()
	m := newStubManager(t, p, nil)
	sub := m.Subscribe(session.SubscribeOptions{})
	t.Cleanup(sub.Close)
	frames := func() []koewire.Message {
		var out []koewire.Message
		for sub.Pending() > 0 {
			ev, _ := sub.Next(context.Background())
			out = append(out, ev.Frame)
		}
		return out
	}

	proj, err := m.CreateProject(koewire.Project{Name: "Uno", Color: "blue", Icon: "folder.fill"})
	if err != nil || proj.ID == "" || proj.Rev != 1 {
		t.Fatalf("project %+v, %v", proj, err)
	}
	ctx := context.Background()
	rec, err := m.Create(ctx, session.CreateRequest{Name: proj.Name, Cwd: t.TempDir(), ProjectID: proj.ID, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	got := frames()
	if len(got) != 3 {
		t.Fatalf("frames %v", got)
	}
	if u, ok := got[0].(*koewire.ProjectUpsert); !ok || u.Project.ID != proj.ID {
		t.Fatalf("first %#v", got[0])
	}
	u, ok := got[1].(*koewire.SessionUpsert)
	if !ok || u.Session.ID != rec.ID() || u.Session.Rev != 1 || *u.Session.ProjectID != proj.ID || u.Session.Status != koewire.SessionStatusStopped {
		t.Fatalf("second %#v", got[1])
	}

	if pu, ok := got[2].(*koewire.ProjectUpsert); !ok || pu.Project.MainSessionID == nil || *pu.Project.MainSessionID != rec.ID() || pu.Project.RootDirectory == nil || *pu.Project.RootDirectory != rec.Session.FullPath {
		t.Fatalf("first folder %#v", got[2])
	}
	ctxText := "contexto"
	if err := m.UpdateProject(proj.ID, func(p *koewire.Project) { p.Context = &ctxText }); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateProject(proj.ID, func(p *koewire.Project) { p.Context = &ctxText }); err != nil {
		t.Fatal(err)
	}
	got = frames()
	if len(got) != 1 {
		t.Fatalf("frames %v", got)
	}
	if pu, ok := got[0].(*koewire.ProjectUpsert); !ok || pu.Project.Rev != 3 || *pu.Project.Context != ctxText {
		t.Fatalf("update %#v", got[0])
	}

	if err := m.DeleteProject(proj.ID); err != nil {
		t.Fatal(err)
	}
	got = frames()
	if len(got) != 2 {
		t.Fatalf("frames %v", got)
	}
	if pr, ok := got[0].(*koewire.ProjectRemoved); !ok || pr.ProjectID != proj.ID {
		t.Fatalf("removed %#v", got[0])
	}
	if pp, ok := got[1].(*koewire.SessionPatch); !ok || !slices.Equal(pp.Unset, []string{"project_id"}) {
		t.Fatalf("orphan %#v", got[1])
	}

	if err := m.Delete(ctx, rec.ID()); err != nil {
		t.Fatal(err)
	}
	got = frames()
	if len(got) != 1 {
		t.Fatalf("frames %v", got)
	}
	if r, ok := got[0].(*koewire.SessionRemoved); !ok || r.SessionID != rec.ID() {
		t.Fatalf("removed %#v", got[0])
	}
}
