// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package voicevocab_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/voicevocab"
	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// The core is the engine the follower reads.
var _ voicevocab.Engine = (*session.Manager)(nil)

// followFixture is an engine with the project «KoeCode» (sessions «KoeCode», «Motor»
// and «Web KoeCode», folders daemon, desktop, docs and .github), a session
// outside any project, Koe's session, and a follower over them.
type followFixture struct {
	t                      *testing.T
	m                      *session.Manager
	project                koewire.Project
	motor, web, loose, koe string

	mu        sync.Mutex
	knowledge map[string][]koewire.KnowledgeEntry

	// vocab collects the session.patch frames that carry a vocabulary.
	vocab func() []*koewire.SessionPatch
}

func newFollowFixture(t *testing.T) *followFixture {
	t.Helper()
	fake := fakeprovider.New(t, script.Script{})
	m, err := session.NewManager(session.Config{StateDir: t.TempDir(), Providers: fake.Providers(), Grace: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })

	root := t.TempDir()
	for _, d := range []string{"daemon", "desktop", "docs", ".github", "node_modules"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := &followFixture{t: t, m: m, knowledge: map[string][]koewire.KnowledgeEntry{}}
	if f.project, err = m.CreateProject(koewire.Project{Name: "KoeCode", RootDirectory: &root}); err != nil {
		t.Fatal(err)
	}
	create := func(req session.CreateRequest) string {
		req.NoStart = true
		if req.Cwd == "" {
			req.Cwd = t.TempDir()
		}
		rec, err := m.Create(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return rec.ID()
	}
	f.motor = create(session.CreateRequest{Name: "Motor", Cwd: root, ProjectID: f.project.ID})
	f.web = create(session.CreateRequest{Name: "Web KoeCode", Cwd: root, ProjectID: f.project.ID})
	f.loose = create(session.CreateRequest{Name: "Suelta"})
	f.koe = create(session.CreateRequest{Name: "Koe", Orchestrator: true})

	// Every vocabulary patch from the follower's start on.
	sub := m.Subscribe(session.SubscribeOptions{})
	t.Cleanup(sub.Close)
	f.vocab = func() []*koewire.SessionPatch {
		var out []*koewire.SessionPatch
		for sub.Pending() > 0 {
			ev, err := sub.Next(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if p, ok := ev.Frame.(*koewire.SessionPatch); ok && p.Changes.VoiceVocabulary != nil {
				out = append(out, p)
			}
		}
		return out
	}

	follower := voicevocab.Start(voicevocab.Deps{
		Engine: m,
		Knowledge: func(projectID string) []koewire.KnowledgeEntry {
			f.mu.Lock()
			defer f.mu.Unlock()
			return slices.Clone(f.knowledge[projectID])
		},
		ListDir: workspace.ListDir,
	})
	t.Cleanup(follower.Close)
	return f
}

// of is the session's current vocabulary.
func (f *followFixture) of(id string) koewire.VoiceVocabulary {
	s, ok := f.m.Session(id)
	if !ok || s.VoiceVocabulary == nil {
		return koewire.VoiceVocabulary{}
	}
	return *s.VoiceVocabulary
}

// eventually waits for the session's vocabulary to satisfy ok.
func (f *followFixture) eventually(what, id string, ok func(koewire.VoiceVocabulary) bool) {
	f.t.Helper()
	testutil.Eventually(f.t, what, 10*time.Second, func() bool { return ok(f.of(id)) })
}

// patchedSessions are the ids of the vocabulary patches until n of them
// arrived.
func (f *followFixture) patchedSessions(n int) []string {
	f.t.Helper()
	var got []*koewire.SessionPatch
	testutil.Eventually(f.t, "vocabulary patches", 10*time.Second, func() bool {
		got = append(got, f.vocab()...)
		return len(got) >= n
	})
	var ids []string
	for _, p := range got {
		ids = append(ids, p.SessionID)
	}
	slices.Sort(ids)
	return ids
}

func sorted(ids ...string) []string { return slices.Sorted(slices.Values(ids)) }

// Start works every session out before it returns: a project's sessions
// get metadata first and folder names once its root is in use. Koe
// gets the engine's names and a session outside any project the fixed list.
func TestFollowerStart(t *testing.T) {
	f := newFollowFixture(t)
	if v := f.of(f.motor); slices.Contains(v.Terms, "daemon") {
		t.Fatal("read an unopened project root")
	}
	if err := f.m.Resume(context.Background(), f.motor); err != nil {
		t.Fatal(err)
	}
	f.eventually("folders after opening the root", f.web, func(v koewire.VoiceVocabulary) bool { return slices.Contains(v.Terms, "daemon") })
	want := []string{"KoeCode", "Koe", "Web KoeCode", "Motor", "daemon", "desktop"}
	for _, id := range []string{f.motor, f.web} {
		if v := f.of(id); !slices.Equal(v.Terms, want) || !slices.Equal(v.Boosted, []string{"KoeCode", "Web KoeCode"}) {
			t.Errorf("project session %s: %+v, want terms %v", id, v, want)
		}
	}
	if v := f.of(f.loose); !slices.Equal(v.Terms, []string{"Koe", "KoeCode"}) || !slices.Equal(v.Boosted, []string{"KoeCode"}) {
		t.Errorf("session outside a project: %+v", v)
	}
	koe := voicevocab.ForKoe(f.m.Sessions(), f.m.Projects()).KoeWire()
	if v := f.of(f.koe); !slices.Equal(v.Terms, koe.Terms) || !slices.Equal(v.Boosted, koe.Boosted) {
		t.Errorf("Koe: %+v, want %+v", v, koe)
	}
	if v := f.of(f.koe); !slices.Contains(v.Terms, "Suelta") || !slices.Contains(v.Terms, "Motor") {
		t.Errorf("Koe without the engine's sessions: %v", v.Terms)
	}
}

// Renaming the project or a session reaches the project's sessions and
// Koe's; a patch of another field sends no vocabulary; knowledge of the
// project, a new session and a deleted one work its sessions out again.
func TestFollowerFollows(t *testing.T) {
	f := newFollowFixture(t)
	f.vocab() // what the start published

	main := *f.project.MainSessionID

	// The project renamed.
	if err := f.m.UpdateProject(f.project.ID, func(p *koewire.Project) { p.Name = "KoeApp" }); err != nil {
		t.Fatal(err)
	}
	if got := f.patchedSessions(4); !slices.Equal(got, sorted(main, f.motor, f.web, f.koe)) {
		t.Fatalf("patched %v after the project's rename, want the main session, Motor, Web KoeCode and Koe", got)
	}
	if v := f.of(f.motor); v.Terms[0] != "KoeApp" || v.Terms[1] != "Koe" || v.Terms[2] != "KoeCode" {
		t.Fatalf("after the rename: %v", v.Terms)
	}
	if v := f.of(f.koe); !slices.Contains(v.Terms, "KoeApp") {
		t.Fatalf("Koe after the rename: %v", v.Terms)
	}

	// The session renamed.
	if err := f.m.RenameSession(f.motor, "MotorGo"); err != nil {
		t.Fatal(err)
	}
	if got := f.patchedSessions(4); !slices.Equal(got, sorted(main, f.motor, f.web, f.koe)) {
		t.Fatalf("patched %v after the session's rename", got)
	}
	for _, id := range []string{f.web, f.koe} {
		if v := f.of(id); !slices.Contains(v.Terms, "MotorGo") || slices.Contains(v.Terms, "Motor") || !slices.Contains(v.Boosted, "MotorGo") {
			t.Fatalf("%s after the session's rename: %+v", id, v)
		}
	}

	// A patch of a field the rule does not read sends
	// nothing. The knowledge saved after it proves the follower got past
	// it: only the project's three sessions are patched.
	if err := f.m.SetWebView(f.web, &koewire.WebView{URL: "http://localhost:3000"}); err != nil {
		t.Fatal(err)
	}
	f.setKnowledge(koewire.KnowledgeEntry{ID: "k1", Title: "notas de voz", Tags: []string{"sherpa-onnx"}})
	if got := f.patchedSessions(3); !slices.Equal(got, sorted(main, f.motor, f.web)) {
		t.Fatalf("patched %v after the web view and the knowledge, want the project's three sessions", got)
	}
	if v := f.of(f.web); !slices.Contains(v.Terms, "sherpa-onnx") {
		t.Fatalf("after the knowledge: %v", v.Terms)
	}

	// Global knowledge counts for no session: the follower ignores it. A
	// new session of the project follows, and the project's are patched.
	f.m.Publish(session.Event{Topic: session.Topic{}, Frame: &koewire.KnowledgeUpsert{Scope: koewire.KnowledgeScopeGlobal, Entry: koewire.KnowledgeEntry{ID: "g", Tags: []string{"GlobalOnly"}}}})
	rec, err := f.m.Create(context.Background(), session.CreateRequest{Name: "CodexNew", Cwd: t.TempDir(), ProjectID: f.project.ID, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.patchedSessions(5); !slices.Equal(got, sorted(main, f.motor, f.web, f.koe, rec.ID())) {
		t.Fatalf("patched %v after a new session", got)
	}
	if v := f.of(rec.ID()); !slices.Contains(v.Terms, "CodexNew") || !slices.Contains(v.Terms, "KoeApp") {
		t.Fatalf("the new session: %v", v.Terms)
	}

	// A deleted session's name leaves the others'.
	if err := f.m.Delete(context.Background(), rec.ID()); err != nil {
		t.Fatal(err)
	}
	if got := f.patchedSessions(4); !slices.Equal(got, sorted(main, f.motor, f.web, f.koe)) {
		t.Fatalf("patched %v after the deletion", got)
	}
	for _, id := range []string{f.motor, f.koe} {
		if v := f.of(id); slices.Contains(v.Terms, "CodexNew") {
			t.Fatalf("%s keeps the deleted session: %v", id, v.Terms)
		}
	}

	// The project's context.
	if _, err := f.m.SetProjectContext(f.project.ID, "Hecho por Think Big Labs.", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := f.patchedSessions(3); !slices.Equal(got, sorted(main, f.motor, f.web)) {
		t.Fatalf("patched %v after the context", got)
	}
	if v := f.of(f.motor); v.Terms[len(v.Terms)-1] != "Think Big Labs" {
		t.Fatalf("after the context: %v", v.Terms)
	}
}

// setKnowledge saves e in the project's knowledge and publishes it, as the
// knowledge store does.
func (f *followFixture) setKnowledge(e koewire.KnowledgeEntry) {
	f.mu.Lock()
	f.knowledge[f.project.ID] = append(f.knowledge[f.project.ID], e)
	f.mu.Unlock()
	pid := f.project.ID
	f.m.Publish(session.Event{Topic: session.ProjectTopic(pid), Frame: &koewire.KnowledgeUpsert{Scope: koewire.KnowledgeScopeProject, ProjectID: &pid, Entry: e}})
}

// A project with a root that cannot be read still has its vocabulary,
// without folders.
func TestFollowerUnreadableRoot(t *testing.T) {
	f := newFollowFixture(t)
	if err := f.m.Resume(context.Background(), f.motor); err != nil {
		t.Fatal(err)
	}
	f.eventually("folders", f.motor, func(v koewire.VoiceVocabulary) bool { return slices.Contains(v.Terms, "daemon") })
	missing := filepath.Join(t.TempDir(), "gone")
	if err := f.m.UpdateProject(f.project.ID, func(p *koewire.Project) { p.RootDirectory = &missing }); err != nil {
		t.Fatal(err)
	}
	f.eventually("no folders", f.motor, func(v koewire.VoiceVocabulary) bool {
		return slices.Equal(v.Terms, []string{"KoeCode", "Koe", "Web KoeCode", "Motor"})
	})
}
