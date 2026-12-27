// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// The project's domain (tasks, context, knowledge) with two clients at once:
// two KoeWire devices (internal/client), an Android phone and an iPhone, both paired
// over TCP+mTLS. Tasks are created, moved and reordered, the project's
// context changed and knowledge saved and searched from each side, and each
// sees what the other did. The session's Claude Code (fakeclaude) gets the
// knowledge folders with --plugin-dir and is told to reload them when a
// procedure changes.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// koewireUntil reads c's events until match accepts one (the others are
// dropped).
func koewireUntil(t *testing.T, c *client.Conn, what string, match func(koewire.Message) bool) koewire.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()
	for {
		f, err := c.Next(ctx)
		if err != nil {
			t.Fatalf("KoeWire: no %s: %v", what, err)
		}
		if match(f.Msg) {
			return f.Msg
		}
	}
}

// koewireTaskUpsert waits for a task.upsert of the project that check accepts.
func koewireTaskUpsert(t *testing.T, c *client.Conn, projectID, what string, check func(koewire.Task) bool) koewire.Task {
	t.Helper()
	return koewireUntil(t, c, what, func(m koewire.Message) bool {
		up, ok := m.(*koewire.TaskUpsert)
		return ok && up.Scope == koewire.TaskScopeProject && up.ScopeID == projectID && check(up.Task)
	}).(*koewire.TaskUpsert).Task
}

// fakeLines are the lines of fakeclaude's log that start (after the time)
// with prefix.
func fakeLines(e *engine, prefix string) []string {
	var out []string
	for _, l := range strings.Split(readFile(e.fakeLog), "\n") {
		_, rest, ok := strings.Cut(l, " ")
		if ok && strings.HasPrefix(rest, prefix) {
			out = append(out, strings.TrimPrefix(rest, prefix))
		}
	}
	return out
}

func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return a == b || err1 == nil && err2 == nil && ra == rb
}

// TestE2EDomainTwoDevices: tasks, the project's context and knowledge from
// two devices at once, each seeing the other's changes; the session gets
// --plugin-dir and /reload-skills.
func TestE2EDomainTwoDevices(t *testing.T) {
	e := startEngineTCP(t, script.Script{})
	android := newKoeWireDevice(t, "android de prueba")
	c4 := android.dial(t, android.pairPIN(t, e))
	iphone := newKoeWireDevice(t, "iphone de prueba")
	ci := iphone.dial(t, iphone.pairPIN(t, e))

	// A session of a project: its Claude Code gets the global folder and
	// the project's, in that order, each with its plugin.json.
	s := createSession(t, e, c4, "dominio")
	pid := client.Deref(s.ProjectID)
	wantDirs := []string{filepath.Join(e.data, "knowledge", "global"), filepath.Join(e.data, "knowledge", "projects", pid)}
	dirs := fakeLines(e, "plugin-dir ")
	if len(dirs) != 2 || !samePath(dirs[0], wantDirs[0]) || !samePath(dirs[1], wantDirs[1]) {
		t.Fatalf("fakeclaude got --plugin-dir %q, want %q\n%s", dirs, wantDirs, readFile(e.fakeLog))
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, ".claude-plugin", "plugin.json")); err != nil {
			t.Fatalf("knowledge folder without its manifest: %v", err)
		}
	}

	// Tasks. Android creates one: the iPhone gets it.
	ids := map[string]string{} // title → id
	ids["Desde Android"] = call(t, c4, koewire.RPCTaskCreate,
		&koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: pid, Title: "Desde Android", Area: ptr("web")}).Task.ID
	koewireTaskUpsert(t, ci, pid, "the task created by Android", func(x koewire.Task) bool {
		return x.ID == ids["Desde Android"] && x.Status == koewire.TaskStatusPending && client.Deref(x.Area) == "web"
	})

	// The iPhone adds two: Android gets them.
	for _, title := range []string{"Desde el iPhone", "Tercera"} {
		call(t, ci, koewire.RPCTaskCreate,
			&koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: pid, Title: title})
		task := koewireTaskUpsert(t, c4, pid, "the task added by the iPhone", func(x koewire.Task) bool { return x.Title == title })
		if task.Status != koewire.TaskStatusPending || task.ID != strings.ToLower(task.ID) {
			t.Fatalf("task added by the iPhone %+v", task)
		}
		ids[title] = task.ID
	}

	// Moving on the board. The iPhone starts "Desde Android" (in
	// progress): Android sees it.
	call(t, ci, koewire.RPCTaskUpdate, &koewire.TaskUpdateParams{
		TaskID: ids["Desde Android"], Status: ptr(koewire.TaskStatusInProgress)})
	koewireTaskUpsert(t, c4, pid, "the task moved by the iPhone", func(x koewire.Task) bool {
		return x.ID == ids["Desde Android"] && x.Status == koewire.TaskStatusInProgress
	})
	// Android finishes "Desde el iPhone" with its resolution: the iPhone
	// sees it done.
	call(t, c4, koewire.RPCTaskUpdate, &koewire.TaskUpdateParams{
		TaskID: ids["Desde el iPhone"], Status: ptr(koewire.TaskStatusDone), Resolution: ptr("Hecho desde Android")})
	koewireTaskUpsert(t, ci, pid, "the task moved by Android", func(x koewire.Task) bool {
		return x.ID == ids["Desde el iPhone"] && x.Status == koewire.TaskStatusDone && x.CompletedAt != nil &&
			client.Deref(x.Resolution) == "Hecho desde Android"
	})

	// Reordering the pending tasks. Android adds a fourth and puts it
	// first: the iPhone gets task.reordered.
	ids["Cuarta"] = call(t, c4, koewire.RPCTaskCreate,
		&koewire.TaskCreateParams{Scope: koewire.TaskScopeProject, ScopeID: pid, Title: "Cuarta"}).Task.ID
	order := func(titles ...string) []string {
		var out []string
		for _, ti := range titles {
			out = append(out, ids[ti])
		}
		return out
	}
	reordered := func(c *client.Conn, what, first, second string) {
		t.Helper()
		koewireUntil(t, c, what, func(m koewire.Message) bool {
			r, ok := m.(*koewire.TaskReordered)
			if !ok || r.ScopeID != pid {
				return false
			}
			a, b := slices.Index(r.TaskIDs, ids[first]), slices.Index(r.TaskIDs, ids[second])
			return a >= 0 && b > a
		})
	}
	re := call(t, c4, koewire.RPCTaskReorder,
		&koewire.TaskReorderParams{Scope: koewire.TaskScopeProject, ScopeID: pid, TaskIDs: order("Cuarta", "Tercera")})
	if !re.Reordered {
		t.Fatalf("task.reorder: %+v", re)
	}
	reordered(ci, "task.reordered from Android", "Cuarta", "Tercera")
	// The iPhone puts them back: Android gets the scope's order.
	call(t, ci, koewire.RPCTaskReorder,
		&koewire.TaskReorderParams{Scope: koewire.TaskScopeProject, ScopeID: pid, TaskIDs: order("Tercera", "Cuarta")})
	reordered(c4, "task.reordered from the iPhone", "Tercera", "Cuarta")
	titles := func(c *client.Conn) []string {
		t.Helper()
		list := call(t, c, koewire.RPCTaskList, &koewire.TaskListParams{Scope: koewire.TaskScopeProject, ScopeID: pid})
		if !slices.Contains(list.Areas, "web") {
			t.Fatalf("task.list areas %v", list.Areas)
		}
		var listed []string
		for _, x := range list.Tasks {
			listed = append(listed, x.Title)
		}
		return listed
	}
	listed := titles(c4)
	if len(listed) != 4 || slices.Index(listed, "Tercera") > slices.Index(listed, "Cuarta") {
		t.Fatalf("task.list %v", listed)
	}
	// And the iPhone's own list is the same.
	if got := titles(ci); !slices.Equal(got, listed) {
		t.Fatalf("the iPhone's task.list %v, Android's %v", got, listed)
	}

	// The project's context. Android sets it: the iPhone gets
	// project.upsert with it.
	contextOf := func(c *client.Conn, what, want string) *koewire.ProjectUpsert {
		t.Helper()
		return koewireUntil(t, c, what, func(m koewire.Message) bool {
			u, ok := m.(*koewire.ProjectUpsert)
			return ok && u.Project.ID == pid && client.Deref(u.Project.Context) == want
		}).(*koewire.ProjectUpsert)
	}
	call(t, c4, koewire.RPCProjectSetContext,
		&koewire.ProjectSetContextParams{ProjectID: pid, Context: "Contexto desde Android"})
	contextOf(ci, "project.upsert with Android's context", "Contexto desde Android")
	// The iPhone sets it: Android gets it, by the user.
	call(t, ci, koewire.RPCProjectSetContext,
		&koewire.ProjectSetContextParams{ProjectID: pid, Context: "Contexto desde el iPhone"})
	up := contextOf(c4, "project.upsert with the iPhone's context", "Contexto desde el iPhone")
	if up.Project.ContextUpdatedAt == nil || up.Project.ContextUpdatedBy == nil {
		t.Fatalf("project.upsert without who and when: %+v", up.Project)
	}

	// Knowledge. Android saves a procedure in the project: the iPhone is
	// told and lists it; the session is told to reload its skills.
	proc := call(t, c4, koewire.RPCKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: koewire.KnowledgeScopeProject, ProjectID: &pid, Kind: ptr(koewire.KnowledgeKindProcedure),
		Title: ptr("Publicar una versión"), Description: ptr("Cuando haya que publicar la app."),
		Tags: []string{"release"}, Body: ptr("1. Sube el build a TestFlight.\n"),
	}).Entry
	koewireUntil(t, ci, "knowledge.upsert of the project", func(m koewire.Message) bool {
		k, ok := m.(*koewire.KnowledgeUpsert)
		return ok && k.Scope == koewire.KnowledgeScopeProject && client.Deref(k.ProjectID) == pid && k.Entry.ID == proc.ID
	})
	entries := call(t, ci, koewire.RPCKnowledgeList,
		&koewire.KnowledgeListParams{Scope: koewire.KnowledgeScopeProject, ProjectID: &pid}).Entries
	if len(entries) != 1 || entries[0].ID != proc.ID || entries[0].Slug != "publicar-una-version" ||
		entries[0].Kind != koewire.KnowledgeKindProcedure || entries[0].Description != "Cuando haya que publicar la app." {
		t.Fatalf("the iPhone's list of the project's knowledge: %+v", entries)
	}
	testutil.Eventually(t, "/reload-skills typed in the session", waitTimeout, func() bool {
		return len(fakeLines(e, "reload-skills")) == 1
	})

	// The iPhone saves a global note: Android gets knowledge.upsert, and
	// the session is not told to reload (a note is no skill).
	note := call(t, ci, koewire.RPCKnowledgeSave, &koewire.KnowledgeSaveParams{
		Scope: koewire.KnowledgeScopeGlobal, Kind: ptr(koewire.KnowledgeKindNote), Title: ptr("Por qué TestFlight"),
		Description: ptr("Antes de publicar fuera de TestFlight."), Tags: []string{"Release"}, Body: ptr("Las betas pasan por TestFlight.\n"),
	}).Entry
	if note.Kind != koewire.KnowledgeKindNote || note.Title != "Por qué TestFlight" {
		t.Fatalf("the iPhone's knowledge.save: %+v", note)
	}
	ku := koewireUntil(t, c4, "knowledge.upsert of the iPhone's note", func(m koewire.Message) bool {
		k, ok := m.(*koewire.KnowledgeUpsert)
		return ok && k.Entry.ID == note.ID
	}).(*koewire.KnowledgeUpsert)
	if ku.Scope != koewire.KnowledgeScopeGlobal || ku.ProjectID != nil || ku.Entry.Author != koewire.KnowledgeAuthorUser ||
		!ku.Entry.Reviewed || !slices.Equal(ku.Entry.Tags, []string{"release"}) {
		t.Fatalf("knowledge.upsert %+v", ku)
	}

	// Android searches: the global base and the project's, both entries.
	hits := call(t, c4, koewire.RPCKnowledgeSearch,
		&koewire.KnowledgeSearchParams{Query: "testflight", ProjectID: &pid}).Hits
	found := map[string]koewire.KnowledgeScope{}
	for _, h := range hits {
		found[h.Entry.ID] = h.Scope
	}
	if len(hits) != 2 || found[proc.ID] != koewire.KnowledgeScopeProject || found[note.ID] != koewire.KnowledgeScopeGlobal {
		t.Fatalf("knowledge.search hits %+v", hits)
	}
	// Only global, without the project.
	hits = call(t, c4, koewire.RPCKnowledgeSearch,
		&koewire.KnowledgeSearchParams{Query: "testflight"}).Hits
	if len(hits) != 1 || hits[0].Entry.ID != note.ID {
		t.Fatalf("knowledge.search without the project %+v", hits)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(fakeLines(e, "reload-skills")); n != 1 {
		t.Fatalf("/reload-skills typed %d times, want 1 (a note does not reload)\n%s", n, readFile(e.fakeLog))
	}
}
