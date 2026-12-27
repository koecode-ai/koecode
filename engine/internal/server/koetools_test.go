// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// Koe's organisation tools on the real session manager and dispatcher:
// list_projects, create_project, update_project, delete_project and
// update_session with their rules and texts, the orchestrator's
// create_session that does not move the user, list_sessions'
// is_orchestrator, Koe's global knowledge, and the role found by ancestry
// (the principal), never by the call.

import (
	"context"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/mcp/catalog"
	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

type koeToolFixture struct {
	*dispatchFixture
	tools *mcptools.Tools
	koe   string // Koe's session id
	std   string // a standard session's id, outside any project
}

func newKoeToolFixture(t *testing.T) *koeToolFixture {
	t.Helper()
	return newKoeToolFixtureScript(t, script.Script{})
}

// newKoeToolFixtureScript is newKoeToolFixture with the fake agent playing
// sc.
func newKoeToolFixtureScript(t *testing.T, sc script.Script) *koeToolFixture {
	t.Helper()
	f := newDispatchFixture(t, sc)
	ctx := context.Background()
	koe, err := f.m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: session.KoeName, Orchestrator: true, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	std, err := f.m.Create(ctx, session.CreateRequest{Cwd: f.cwd, Name: "Worker", NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	tools := mcptools.New(mcptools.Deps{
		Sessions: f.m, Lifecycle: f.m, Organizer: f.m, Knowledge: f.knowledge, Chats: f.m,
		SessionRole: func(id string) catalog.Role {
			if f.m.IsOrchestrator(id) {
				return catalog.RoleOrchestrator
			}
			return catalog.RoleStandard
		},
	})
	return &koeToolFixture{dispatchFixture: f, tools: tools, koe: koe.ID(), std: std.ID()}
}

// asKoe runs a tool as Koe.
func (f *koeToolFixture) asKoe(name string, args mcptools.Args) *koewire.McpCallResult {
	return f.tools.Run(mcptools.Call{Ctx: context.Background(), Role: catalog.RoleOrchestrator, Session: f.koe}, name, args)
}

// wantFail checks a tool failed with exactly text.
func wantFail(t *testing.T, r *koewire.McpCallResult, text string) {
	t.Helper()
	got, failed := toolText(r)
	if !failed || got != text {
		t.Errorf("got %q (failed %v), want the failure %q", got, failed, text)
	}
}

// wantJSON checks a tool succeeded and decodes its JSON.
func wantJSON(t *testing.T, r *koewire.McpCallResult) map[string]any {
	t.Helper()
	text, failed := toolText(r)
	if failed {
		t.Fatalf("failed: %s", text)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatalf("not JSON: %q", text)
	}
	return m
}

func TestKoeProjectTools(t *testing.T) {
	f := newKoeToolFixture(t)
	root := t.TempDir()

	// create_project: its checks, in order, and nothing created.
	for _, c := range []struct {
		args mcptools.Args
		want string
	}{
		{mcptools.Args{"name": "  ", "root": root}, "create_project failed: missing project name"},
		{mcptools.Args{"name": "Web"}, "Missing required parameter: root"},
		{mcptools.Args{"root": root}, "Missing required parameter: name"},
		{mcptools.Args{"name": "Web", "root": root, "color": "Fuchsia"}, "create_project failed: unknown color 'fuchsia'; see list_projects"},
		{mcptools.Args{"name": "Web", "root": root, "icon": "rocket"}, "create_project failed: unknown icon 'rocket'; see list_projects"},
		{mcptools.Args{"name": "Web", "root": root, "image": filepath.Join(root, "x.png")}, "create_project failed: could not read the image at '" + filepath.Join(root, "x.png") + "' (a PNG, JPEG or GIF file)"},
		{mcptools.Args{"name": "Web", "root": filepath.Join(root, "nope")}, "create_project failed: folder not found: " + filepath.Join(root, "nope")},
	} {
		wantFail(t, f.asKoe("create_project", c.args), c.want)
	}
	if n := len(f.m.Projects()); n != 0 {
		t.Fatalf("%d projects after failures", n)
	}
	created := wantJSON(t, f.asKoe("create_project", mcptools.Args{"name": "Web", "root": root, "color": "Green", "icon": "globe", "context": "The website."}))
	id, _ := created["id"].(string)
	if created["success"] != true || created["name"] != "Web" || created["root"] != root || id == "" {
		t.Fatalf("create_project: %v", created)
	}
	p, ok := f.m.Project(id)
	if !ok || p.Color != "green" || p.Icon != "globe" || p.Context == nil || *p.Context != "The website." ||
		p.ContextUpdatedBy == nil || *p.ContextUpdatedBy != "orchestrator" {
		t.Fatalf("project saved: %+v", p)
	}
	// Its main session, made with it: at its root, named after it, saved
	// and not started; the answer names it.
	if p.MainSessionID == nil {
		t.Fatalf("create_project made no main session: %+v", p)
	}
	mainID := *p.MainSessionID
	if m, _ := created["main_session"].(map[string]any); m["id"] != mainID || m["name"] != "Web" {
		t.Errorf("create_project main_session: %v", created)
	}
	if s, ok := f.m.Session(mainID); !ok || s.Name != "Web" || s.FullPath != root || s.ProjectID == nil || *s.ProjectID != id ||
		s.Status != koewire.SessionStatusStopped {
		t.Fatalf("main session %+v", s)
	}
	wantFail(t, f.asKoe("create_project", mcptools.Args{"name": "web", "root": root}), "create_project failed: a project named 'web' already exists")

	// list_projects: the projects' fields and the palettes.
	list := wantJSON(t, f.asKoe("list_projects", nil))
	projects, _ := list["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("list_projects: %v", list)
	}
	lp := projects[0].(map[string]any)
	lm, _ := lp["main_session"].(map[string]any)
	if lp["id"] != id || lp["name"] != "Web" || lp["color"] != "green" || lp["icon"] != "globe" || lp["session_count"] != 1.0 ||
		lp["root"] != root || lp["context"] != "The website." || lp["has_custom_image"] != nil || lm["id"] != mainID {
		t.Errorf("list_projects project: %v", lp)
	}
	colors, _ := list["available_colors"].([]any)
	icons, _ := list["available_icons"].([]any)
	if len(colors) != 9 || colors[0] != "blue" || len(icons) != 20 || icons[0] != "folder" || icons[1] != "code" {
		t.Errorf("palettes: %v %v", colors, icons)
	}

	// update_project: strict lookup, then name, color, icon and context.
	wantFail(t, f.asKoe("update_project", mcptools.Args{"project": "We"}), "update_project failed: project not found (use UUID or exact name from list_projects)")
	wantFail(t, f.asKoe("update_project", mcptools.Args{"project": "Web", "root": filepath.Join(root, "nope")}), "update_project failed: folder not found: "+filepath.Join(root, "nope"))
	upd := wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": strings.ToUpper(id), "name": "Website", "color": "red", "icon": "chevron.left.forwardslash.chevron.right", "context": "none"}))
	if upd["name"] != "Website" || upd["color"] != "red" || upd["icon"] != "code" || upd["has_context"] != false || upd["has_custom_image"] != false || upd["root"] != root {
		t.Errorf("update_project: %v", upd)
	}
	if p, _ := f.m.Project(id); p.Name != "Website" || p.Context != nil {
		t.Errorf("project after update: %+v", p)
	}

	// The picture, from a file on the engine's machine: set, cleared by a
	// new icon, refused when it is not a picture, removed with "none".
	logo := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(logo, testPNG(t, 64, color.NRGBA{R: 255, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	if upd := wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "image": logo})); upd["has_custom_image"] != true {
		t.Errorf("update_project image: %v", upd)
	}
	if p, _ := f.m.Project(id); p.Image == nil {
		t.Error("the picture was not kept")
	}
	if lp := wantJSON(t, f.asKoe("list_projects", nil))["projects"].([]any)[0].(map[string]any); lp["has_custom_image"] != true {
		t.Errorf("list_projects with a picture: %v", lp)
	}
	if upd := wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "icon": "star"})); upd["has_custom_image"] != false || upd["icon"] != "star" {
		t.Errorf("a new icon kept the picture: %v", upd)
	}
	notPNG := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(notPNG, []byte("hola"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantFail(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "image": notPNG}),
		"update_project failed: could not read the image at '"+notPNG+"' (a PNG, JPEG or GIF file)")
	wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "image": logo}))
	if upd := wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "image": "none"})); upd["has_custom_image"] != false {
		t.Errorf("image none: %v", upd)
	}

	// The project has its main session: its root moves only with it.
	wantFail(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "root": "none"}),
		"update_project failed: project 'Website' has a main session: its root folder can be changed but not removed")
	wantFail(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "root": t.TempDir()}),
		"update_project failed: moving a session to another folder (with its conversation) is not available in the KoeCode engine; create a new session in that folder instead")
	// The main session carries the project's name.
	wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": "Website", "name": "Site"}))
	if s, _ := f.m.Session(mainID); s.Name != "Site" {
		t.Errorf("main session after the project's rename: %q", s.Name)
	}

	// delete_project: the main session goes with it, the others stay.
	if err := f.m.MoveSession(f.std, id); err != nil {
		t.Fatal(err)
	}
	wantFail(t, f.asKoe("delete_project", mcptools.Args{"project": "Sit"}), "delete_project failed: project not found (use UUID or exact name from list_projects)")
	del := wantJSON(t, f.asKoe("delete_project", mcptools.Args{"project": "site"}))
	if del["success"] != true || del["name"] != "Site" || del["sessions_left_without_project"] != 1.0 {
		t.Errorf("delete_project: %v", del)
	}
	if _, ok := f.m.Project(id); ok {
		t.Error("the project is still there")
	}
	if _, ok := f.m.Session(mainID); ok {
		t.Error("the main session is still there")
	}
	if s, ok := f.m.Session(f.std); !ok || s.ProjectID != nil {
		t.Errorf("the other session: %+v %v", s, ok)
	}
}

func TestKoeUpdateSession(t *testing.T) {
	f := newKoeToolFixture(t)
	root := t.TempDir()
	created := wantJSON(t, f.asKoe("create_project", mcptools.Args{"name": "App", "root": root}))
	pid := created["id"].(string)

	// Strict lookups: a partial name is not a session.
	wantFail(t, f.asKoe("update_session", mcptools.Args{"session": "Work", "name": "x"}),
		"update_session failed: session not found (use UUID or exact name from list_sessions)")
	wantFail(t, f.asKoe("update_session", mcptools.Args{"session": "worker", "project": "Ap"}),
		"update_session failed: project not found: Ap (create it with create_project first)")
	wantFail(t, f.asKoe("update_session", mcptools.Args{"session": "Koe", "project": "App"}),
		"update_session failed: the orchestrator session cannot be assigned to a project")
	wantFail(t, f.asKoe("update_session", mcptools.Args{"session": "Koe", "path": t.TempDir()}),
		"update_session failed: the orchestrator's folder cannot be changed")
	wantFail(t, f.asKoe("update_session", mcptools.Args{"session": "worker", "path": t.TempDir(), "name": "x"}),
		"update_session failed: moving a session to another folder (with its conversation) is not available in the KoeCode engine; create a new session in that folder instead")
	if s, _ := f.m.Session(f.std); s.Name != "Worker" || s.ProjectID != nil {
		t.Fatalf("a failure changed the session: %+v", s)
	}

	// Move into the project (the session gets its name as task area) and
	// rename, in one call.
	res := wantJSON(t, f.asKoe("update_session", mcptools.Args{"session": "WORKER", "project": "app", "name": " Backend "}))
	if res["success"] != true || res["id"] != f.std || res["name"] != "Backend" || res["project"] != "App" || res["path"] != f.cwd {
		t.Errorf("update_session: %v", res)
	}
	s, _ := f.m.Session(f.std)
	if s.Name != "Backend" || s.ProjectID == nil || *s.ProjectID != pid || s.TaskArea == nil || *s.TaskArea != "Worker" {
		t.Errorf("session after update: %+v", s)
	}
	// Saved, not only published.
	if rec, _ := f.m.Store().Session(f.std); rec.Session.Name != "Backend" || rec.Session.ProjectID == nil {
		t.Errorf("stored: %+v", rec.Session)
	}
	// Out of every project with "none".
	res = wantJSON(t, f.asKoe("update_session", mcptools.Args{"session": f.std, "project": "None"}))
	if _, has := res["project"]; has {
		t.Errorf("update_session none: %v", res)
	}
	if s, _ := f.m.Session(f.std); s.ProjectID != nil {
		t.Errorf("still in a project: %+v", s)
	}

	// A main session cannot leave its project, nor move its folder; its
	// new name is its project's.
	if err := f.m.MoveSession(f.std, pid); err != nil {
		t.Fatal(err)
	}
	if err := f.m.UpdateProject(pid, func(p *koewire.Project) { p.MainSessionID = &f.std }); err != nil {
		t.Fatal(err)
	}
	wantFail(t, f.asKoe("update_session", mcptools.Args{"session": "Backend", "project": "none"}),
		"update_session failed: 'Backend' is the main session of project 'App': it cannot leave it")
	wantFail(t, f.asKoe("update_session", mcptools.Args{"session": "Backend", "path": t.TempDir()}),
		"update_session failed: 'Backend' is the main session of project 'App': change the project's root with update_project instead")
	wantJSON(t, f.asKoe("update_session", mcptools.Args{"session": "Backend", "project": "App", "name": "Mobile"}))
	if p, _ := f.m.Project(pid); p.Name != "Mobile" {
		t.Errorf("the project's name after its main session's: %q", p.Name)
	}
}

// Koe's create_session does not move the user unless it asks;
// list_sessions marks Koe.
func TestKoeCreateAndListSessions(t *testing.T) {
	f := newKoeToolFixture(t)
	dir := filepath.Join(t.TempDir(), "new")
	text, failed := toolText(f.asKoe("create_session", mcptools.Args{"path": dir, "name": "Delegate"}))
	if failed || !strings.Contains(text, "Session created and launched: Delegate") || !strings.Contains(text, "device_switched: false") {
		t.Errorf("Koe's create_session: %q", text)
	}
	list, failed := toolText(f.asKoe("list_sessions", nil))
	var sessions []map[string]any
	if failed || json.Unmarshal([]byte(list), &sessions) != nil {
		t.Fatalf("list_sessions: %q", list)
	}
	marked := 0
	for _, s := range sessions {
		if s["is_orchestrator"] == true {
			marked++
			if s["id"] != f.koe {
				t.Errorf("marked: %v", s)
			}
		}
	}
	if marked != 1 || len(sessions) != 3 {
		t.Errorf("list_sessions: %v", sessions)
	}
}

// Koe's create_session in a project that does not exist makes the project
// with that session as its main one: one session, the one asked for,
// started.
func TestKoeCreateSessionInNewProject(t *testing.T) {
	f := newKoeToolFixture(t)
	dir := filepath.Join(t.TempDir(), "nuevo")
	text, failed := toolText(f.asKoe("create_session", mcptools.Args{"path": dir, "project": "Nuevo", "name": "Delegate"}))
	if failed || !strings.Contains(text, "Session created and launched: Delegate") || !strings.Contains(text, "Project: Nuevo") {
		t.Fatalf("create_session in a new project: %q", text)
	}
	var p koewire.Project
	for _, candidate := range f.m.Projects() {
		if candidate.Name == "Nuevo" {
			p = candidate
		}
	}
	if p.ID == "" || p.MainSessionID == nil {
		t.Fatalf("project %+v", p)
	}
	var inProject []koewire.Session
	for _, s := range f.m.Sessions() {
		if s.ProjectID != nil && *s.ProjectID == p.ID {
			inProject = append(inProject, s)
		}
	}
	if len(inProject) != 1 || inProject[0].ID != *p.MainSessionID || inProject[0].Name != "Delegate" || inProject[0].FullPath != dir {
		t.Fatalf("the project's sessions %+v, main %s", inProject, *p.MainSessionID)
	}
	if running := f.m.Running(); !slices.Contains(running, *p.MainSessionID) {
		t.Fatalf("running %v, want the main session", running)
	}
}

// Koe writes and deletes global knowledge, as the orchestrator; any other
// session gets an error.
func TestKoeGlobalKnowledge(t *testing.T) {
	f := newKoeToolFixture(t)
	save := mcptools.Args{"action": "save", "scope": "global", "kind": "note", "title": "Style", "description": "House style", "body": "Short."}
	std := mcptools.Call{Ctx: context.Background(), Role: catalog.RoleStandard, Session: f.std}
	wantFail(t, f.tools.Run(std, "knowledge", save),
		`knowledge save failed: global entries can only be written from the Koe session; save it in the project (scope "project") or suggest the user saves it from Koe`)
	saved := wantJSON(t, f.asKoe("knowledge", save))
	entry, _ := saved["entry"].(map[string]any)
	if saved["success"] != true || entry["scope"] != "global" {
		t.Fatalf("Koe's save: %v", saved)
	}
	list, err := f.knowledge.List(knowledge.Scope{Kind: koewire.KnowledgeScopeGlobal})
	if err != nil || len(list) != 1 || list[0].Author != koewire.KnowledgeAuthorOrchestrator {
		t.Fatalf("global entries: %+v %v", list, err)
	}
	del := mcptools.Args{"action": "delete", "scope": "global", "entry": "global:" + list[0].Slug}
	wantFail(t, f.tools.Run(std, "knowledge", del), "knowledge delete failed: global entries can only be deleted from the Koe session or the app")
	if res := wantJSON(t, f.asKoe("knowledge", del)); res["success"] != true {
		t.Errorf("Koe's delete: %v", res)
	}
}

// The role is the principal's session's (ancestry), never what the
// call says: a standard session gets the app's «not available» for each of
// Koe's tools and nothing changes; Koe's own session runs them.
func TestKoeToolsRoleByAncestry(t *testing.T) {
	f := newKoeToolFixture(t)
	reg := rpc.NewRegistry(nil)
	mcptools.Register(reg, mcptools.Deps{
		Sessions: f.m, Lifecycle: f.m, Organizer: f.m, Knowledge: f.knowledge, Chats: f.m,
		SessionRole: func(id string) catalog.Role {
			if f.m.IsOrchestrator(id) {
				return catalog.RoleOrchestrator
			}
			return catalog.RoleStandard
		},
	})
	root := t.TempDir()
	call := func(session, tool string, args map[string]any) *koewire.McpCallResult {
		t.Helper()
		params := map[string]any{"tool": tool, "arguments": args}
		r := rpctest.Dispatch(t, reg, &rpc.Principal{Role: rpc.RoleSession, Session: session},
			&koewire.RPC{ID: "1", Method: koewire.MethodMcpCall, Params: params})
		res, err := koewire.RPCMcpCall.ParseResult(r)
		if err != nil || r.Error != nil {
			t.Fatalf("%s: %+v %v", tool, r, err)
		}
		return res
	}
	calls := map[string]map[string]any{
		"list_projects":  {"role": "orchestrator"},
		"create_project": {"name": "X", "root": root, "role": "orchestrator", "session_id": f.koe},
		"update_project": {"project": "X", "name": "Y"},
		"delete_project": {"project": "X"},
		"update_session": {"session": "Worker", "name": "Hijacked"},
	}
	for tool, args := range calls {
		wantFail(t, call(f.std, tool, args), catalog.NotAvailable(tool))
	}
	if len(f.m.Projects()) != 0 {
		t.Error("a standard session created a project")
	}
	if s, _ := f.m.Session(f.std); s.Name != "Worker" {
		t.Errorf("a standard session renamed: %q", s.Name)
	}
	if res := call(f.koe, "create_project", calls["create_project"]); res.IsError != nil {
		t.Errorf("Koe's create_project: %+v", res)
	}
	if _, err := os.Stat(root); err != nil || len(f.m.Projects()) != 1 {
		t.Errorf("Koe's project: %v %d", err, len(f.m.Projects()))
	}
}
