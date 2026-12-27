// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The voice vocabulary over KoeWire (Session.voice_vocabulary): what a client gets, how it
// follows the project's changes without asking, and what a client without
// it gets.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/domain/voicevocab"
	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// vocabFixture is a dispatch fixture whose engine runs the voice
// vocabulary's follower, as cmd/koecode
// does, with the folders daemon, desktop, docs and .github in its cwd (the
// project's root).
type vocabFixture struct {
	*dispatchFixture
}

func newVocabFixture(t *testing.T) *vocabFixture {
	t.Helper()
	f := newDispatchFixture(t, script.Script{})
	for _, d := range []string{"daemon", "desktop", "docs", ".github"} {
		if err := os.Mkdir(filepath.Join(f.cwd, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	follower := voicevocab.Start(voicevocab.Deps{
		Engine: f.m,
		Knowledge: func(projectID string) []koewire.KnowledgeEntry {
			entries, _ := f.knowledge.List(knowledge.Project(projectID))
			return entries
		},
		ListDir: workspace.ListDir,
	})
	t.Cleanup(follower.Close)
	return &vocabFixture{f}
}

// project creates the project name over KoeWire (by a), rooted in the cwd.
func (f *vocabFixture) project(t *testing.T, a *testclient.KoeWire, name string) string {
	t.Helper()
	created, err := koewire.RPCProjectCreate.ParseResult(a.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: name, RootDirectory: f.cwd}))
	if err != nil {
		t.Fatal(err)
	}
	return created.Project.ID
}

// session saves a session (not started) named name in projectID ("":
// none; koe: Koe's) and returns its id.
func (f *vocabFixture) session(t *testing.T, name, projectID string, koe bool) string {
	t.Helper()
	cwd := f.cwd
	if projectID == "" {
		cwd = t.TempDir()
	}
	rec, err := f.m.Create(context.Background(), session.CreateRequest{Name: name, Cwd: cwd, ProjectID: projectID, NoStart: true, Orchestrator: koe})
	if err != nil {
		t.Fatal(err)
	}
	return rec.ID()
}

// vocabWatch reads c's frames until, for each session of want, the last
// vocabulary a session.patch brought satisfies want's check. It returns
// every vocabulary patch read, by session, in their order.
func vocabWatch(t *testing.T, c *testclient.KoeWire, want map[string]func(koewire.VoiceVocabulary) bool) map[string][]koewire.VoiceVocabulary {
	t.Helper()
	got := map[string][]koewire.VoiceVocabulary{}
	pending := func() []string {
		var out []string
		for id, ok := range want {
			if l := got[id]; len(l) == 0 || !ok(l[len(l)-1]) {
				out = append(out, id)
			}
		}
		return out
	}
	ctx := ctxT(t)
	for len(pending()) > 0 {
		fr, _, err := c.Frame(ctx)
		if err != nil {
			t.Fatalf("waiting for the vocabulary of %v: %v (got %+v)", pending(), err, got)
		}
		if p, ok := fr.Msg.(*koewire.SessionPatch); ok && p.Changes.VoiceVocabulary != nil {
			got[p.SessionID] = append(got[p.SessionID], *p.Changes.VoiceVocabulary)
		}
	}
	return got
}

// is is the check that a vocabulary is exactly terms and boosted.
func is(terms, boosted []string) func(koewire.VoiceVocabulary) bool {
	return func(v koewire.VoiceVocabulary) bool {
		return slices.Equal(v.Terms, terms) && slices.Equal(v.Boosted, boosted)
	}
}

// listed is the session id's voice vocabulary as session.list gives it to
// c (nil: none).
func listed(t *testing.T, c *testclient.KoeWire, id string) *koewire.VoiceVocabulary {
	t.Helper()
	list, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.Sessions, func(s koewire.Session) bool { return s.ID == id })
	if i < 0 {
		t.Fatalf("session.list without %s", id)
	}
	return list.Sessions[i].VoiceVocabulary
}

// A project's session gets, by session.patch and in session.list, its
// project's name, Koe and KoeCode, its sessions, its root's folders (not
// docs nor .github), its knowledge's tags and its context, with the names
// written as one term boosted.
func TestKoeWireVoiceVocabulary(t *testing.T) {
	f := newVocabFixture(t)
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	w := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	pid := f.project(t, a, "KoeCode")
	motor := f.session(t, "Motor", pid, false)
	if err := f.m.Resume(context.Background(), motor); err != nil {
		t.Fatal(err)
	}
	f.session(t, "Web KoeCode", pid, false)
	f.session(t, "CodexNew", pid, false)
	if _, err := koewire.RPCKnowledgeSave.ParseResult(a.Call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: koewire.KnowledgeScopeProject, ProjectID: &pid, Kind: new(koewire.KnowledgeKindNote),
		Title: new("notas de voz"), Description: new("para la voz."), Tags: []string{"sherpa-onnx"}, Body: new("x"),
	})); err != nil {
		t.Fatal(err)
	}
	if res := a.Call(koewire.MethodProjectSetContext, &koewire.ProjectSetContextParams{ProjectID: pid, Context: "Hecho por Think Big Labs."}); res.Error != nil {
		t.Fatal(res.Error)
	}

	terms := []string{"KoeCode", "Koe", "CodexNew", "Web KoeCode", "Motor", "daemon", "desktop", "sherpa-onnx", "Think Big Labs"}
	boosted := []string{"KoeCode", "CodexNew", "Web KoeCode"}
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{motor: is(terms, boosted)})
	if v := listed(t, a, motor); v == nil || !is(terms, boosted)(*v) {
		t.Fatalf("session.list's vocabulary %+v, want %v boosting %v", v, terms, boosted)
	}
}

// Renaming the project (project.update)
// and then a session reaches a client, without it asking, as the
// session.patch with the new vocabulary of the project's sessions and of
// Koe's.
func TestKoeWireVoiceVocabularyFollowsRenames(t *testing.T) {
	f := newVocabFixture(t)
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	w := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	pid := f.project(t, a, "KoeCode")
	motor := f.session(t, "Motor", pid, false)
	if err := f.m.Resume(context.Background(), motor); err != nil {
		t.Fatal(err)
	}
	web := f.session(t, "Web KoeCode", pid, false)
	koe := f.session(t, "Koe", "", true)
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{
		motor: is([]string{"KoeCode", "Koe", "Web KoeCode", "Motor", "daemon", "desktop"}, []string{"KoeCode", "Web KoeCode"}),
		web:   is([]string{"KoeCode", "Koe", "Web KoeCode", "Motor", "daemon", "desktop"}, []string{"KoeCode", "Web KoeCode"}),
		koe:   is([]string{"Koe", "KoeCode", "Web KoeCode", "Motor"}, []string{"KoeCode", "Web KoeCode"}),
	})

	// The project becomes KoeApp: first in its sessions' terms, KoeCode
	// stays as the fixed term; Koe's gets it with the project's main
	// session, renamed with it, after the newer sessions.
	name := "KoeApp"
	if res := a.Call(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: pid, Name: &name}); res.Error != nil {
		t.Fatal(res.Error)
	}
	inProject := is([]string{"KoeApp", "Koe", "KoeCode", "Web KoeCode", "Motor", "daemon", "desktop"}, []string{"KoeApp", "KoeCode", "Web KoeCode"})
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{
		motor: inProject,
		web:   inProject,
		koe:   is([]string{"Koe", "KoeCode", "Web KoeCode", "Motor", "KoeApp"}, []string{"KoeCode", "Web KoeCode", "KoeApp"}),
	})

	// Motor becomes MotorGo: in every session of the project and in Koe's,
	// boosted (it has a capital inside).
	if err := f.m.RenameSession(motor, "MotorGo"); err != nil {
		t.Fatal(err)
	}
	inProject = is([]string{"KoeApp", "Koe", "KoeCode", "Web KoeCode", "MotorGo", "daemon", "desktop"}, []string{"KoeApp", "KoeCode", "Web KoeCode", "MotorGo"})
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{
		motor: inProject,
		web:   inProject,
		koe:   is([]string{"Koe", "KoeCode", "Web KoeCode", "MotorGo", "KoeApp"}, []string{"KoeCode", "Web KoeCode", "MotorGo", "KoeApp"}),
	})
}

// Creating and deleting a session,
// saving and deleting knowledge and project.set_context work the
// vocabularies out again; after the first root lookup, activity sends
// no vocabulary; after a resync with a gap, session.list has the current
// one.
func TestKoeWireVoiceVocabularyRecomputes(t *testing.T) {
	f := newVocabFixture(t)
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	w := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	pid := f.project(t, a, "KoeCode")
	motor := f.session(t, "Motor", pid, false)
	koe := f.session(t, "Koe", "", true)
	base := []string{"KoeCode", "Koe", "Motor"}
	folders := []string{"daemon", "desktop"}
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{
		motor: is(base, []string{"KoeCode"}),
		koe:   is([]string{"Koe", "KoeCode", "Motor"}, []string{"KoeCode"}),
	})

	// A session created over KoeWire (session.create starts it): in Motor's and
	// in Koe's, and its own.
	created, err := koewire.RPCSessionCreate.ParseResult(a.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: pid, Name: new("Tauri2")}))
	if err != nil {
		t.Fatal(err)
	}
	tauri := created.Session.ID
	opened := []string{"KoeCode", "Koe", "Tauri2", "Motor"}
	withTauri := is(slices.Concat(opened, folders), []string{"KoeCode", "Tauri2"})
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{
		motor: withTauri,
		tauri: withTauri,
		koe:   is([]string{"Koe", "KoeCode", "Tauri2", "Motor"}, []string{"KoeCode", "Tauri2"}),
	})

	// The first start supplied the folders. Further activity is silent. The
	// follower handles the bus in order, so the context's vocabulary comes
	// after anything those changes could have sent.
	waitSessionRunning(t, a, tauri)
	if res := a.Call(koewire.MethodProjectSetContext, &koewire.ProjectSetContextParams{ProjectID: pid, Context: "Hecho por Think Big Labs."}); res.Error != nil {
		t.Fatal(res.Error)
	}
	withContext := is(slices.Concat(opened, folders, []string{"Think Big Labs"}), []string{"KoeCode", "Tauri2"})
	got := vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{motor: withContext, tauri: withContext})
	for _, id := range []string{motor, tauri} {
		if len(got[id]) != 1 {
			t.Errorf("session %s got %d vocabularies for one change of the context: %+v", id, len(got[id]), got[id])
		}
	}
	if _, ok := got[koe]; ok {
		t.Errorf("Koe's vocabulary sent again for a project's context: %+v", got[koe])
	}

	// Knowledge saved and deleted.
	saved, err := koewire.RPCKnowledgeSave.ParseResult(a.Call(koewire.MethodKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: koewire.KnowledgeScopeProject, ProjectID: &pid, Kind: new(koewire.KnowledgeKindNote),
		Title: new("notas de voz"), Description: new("para la voz."), Tags: []string{"sherpa-onnx"}, Body: new("x"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	withTag := is(slices.Concat(opened, folders, []string{"sherpa-onnx", "Think Big Labs"}), []string{"KoeCode", "Tauri2"})
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{motor: withTag, tauri: withTag})
	if res := a.Call(koewire.MethodKnowledgeDelete, &koewire.KnowledgeDeleteParams{Scope: koewire.KnowledgeScopeProject, ProjectID: &pid, EntryID: saved.Entry.ID}); res.Error != nil {
		t.Fatal(res.Error)
	}
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{motor: withContext, tauri: withContext})

	// The session deleted: out of Motor's and Koe's.
	if res := a.Call(koewire.MethodSessionDelete, &koewire.SessionDeleteParams{SessionID: tauri}); res.Error != nil {
		t.Fatal(res.Error)
	}
	vocabWatch(t, w, map[string]func(koewire.VoiceVocabulary) bool{
		motor: is(slices.Concat(base, folders, []string{"Think Big Labs"}), []string{"KoeCode"}),
		koe:   is([]string{"Koe", "KoeCode", "Motor"}, []string{"KoeCode"}),
	})

	// A resync with a gap (another run's boot): session.list has every
	// session's current vocabulary.
	other := "00000000-0000-4000-8000-000000000000"
	if done, _ := resyncKoeWire(t, w, 0, &other); !done.Gap {
		t.Fatalf("resync %+v, want a gap", done)
	}
	list, err := koewire.RPCSessionList.ParseResult(w.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Sessions) != 3 { // Motor, Koe and the project's main session
		t.Fatalf("session.list %+v", list.Sessions)
	}
	for _, s := range list.Sessions {
		cur, _ := f.m.Session(s.ID)
		if s.VoiceVocabulary == nil || cur.VoiceVocabulary == nil || !is(cur.VoiceVocabulary.Terms, cur.VoiceVocabulary.Boosted)(*s.VoiceVocabulary) {
			t.Errorf("session %s after the resync: %+v, current %+v", s.ID, s.VoiceVocabulary, cur.VoiceVocabulary)
		}
	}
}
