// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/wire/koewire"
)

const projOther = "0a000000-0000-4000-8000-000000000002"

// newContextTools are the session tools with an organizer, a second
// project «Other» with a context, and the changes ContextChanged heard.
func newContextTools(t *testing.T) (*Tools, *liveSessions, *[]autonomy.LogProjectContextChange) {
	t.Helper()
	tl, live, _ := newSessionTools(t)
	tl.deps.Organizer = &goldenOrganizer{live: live}
	app := "A shop."
	other := "Another project."
	live.projects[0].Context = &app
	live.projects = append(live.projects, koewire.Project{ID: projOther, Name: "Other", Color: "blue", Context: &other})
	var heard []autonomy.LogProjectContextChange
	tl.deps.ContextChanged = func(c autonomy.LogProjectContextChange) { heard = append(heard, c) }
	return tl, live, &heard
}

func contextCall(tl *Tools, session string, args Args) *koewire.McpCallResult {
	return tl.Run(Call{Ctx: context.Background(), Session: session}, "project_context", args)
}

// contextResult is a successful call's result, decoded.
func contextResult(t *testing.T, r *koewire.McpCallResult) map[string]any {
	t.Helper()
	if isError(r) {
		t.Fatalf("refused: %s", text(r))
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text(r)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The project's main session changes its own project's context, and only
// that: the change is heard (the user's log and Koe) with the text before
// and after, the same text again is no change, and the other fields and
// projects named in the arguments are left alone.
func TestProjectContextMainSessionEdits(t *testing.T) {
	tl, live, heard := newContextTools(t)
	res := contextCall(tl, sessMain, Args{"context": "A shop.\nPayments go through Stripe.",
		"project": "Other", "name": "Renamed", "color": "red", "root": "/elsewhere"})
	if out := contextResult(t, res); out["changed"] != true || out["project"] != "App" || out["context"] != "A shop.\nPayments go through Stripe." {
		t.Errorf("result %v", out)
	}
	app, _ := live.Project(projApp)
	if app.Context == nil || *app.Context != "A shop.\nPayments go through Stripe." || app.Name != "App" || app.Color != "" || *app.RootDirectory == "/elsewhere" {
		t.Errorf("App after the change: %+v", app)
	}
	other, _ := live.Project(projOther)
	if *other.Context != "Another project." || other.Name != "Other" || other.Color != "blue" {
		t.Errorf("Other touched: %+v", other)
	}
	want := autonomy.LogProjectContextChange{ProjectID: projApp, ProjectName: "App", SessionID: sessMain, SessionName: "App",
		Before: "A shop.", After: "A shop.\nPayments go through Stripe."}
	if len(*heard) != 1 || (*heard)[0] != want {
		t.Fatalf("heard %+v, want %+v", *heard, want)
	}
	// The same text again: nothing heard.
	if out := contextResult(t, contextCall(tl, sessMain, Args{"context": "A shop.\nPayments go through Stripe."})); out["changed"] != false || len(*heard) != 1 {
		t.Errorf("same text: %v, heard %d", out, len(*heard))
	}
	// «none» clears it.
	if res := contextCall(tl, sessMain, Args{"context": "none"}); isError(res) {
		t.Fatalf("clear: %s", text(res))
	}
	if len(*heard) != 2 || (*heard)[1].After != "" || (*heard)[1].Before != want.After {
		t.Errorf("clear heard %+v", *heard)
	}
}

// Any session of the project reads the context; one that is not the main
// session is refused a change and told to propose it to the main session.
// A session outside any project, and a caller that is no session, are
// refused; Koe does not see the tool.
func TestProjectContextOthersAreRefused(t *testing.T) {
	tl, live, heard := newContextTools(t)
	if out := contextResult(t, contextCall(tl, sessCaller, Args{})); out["context"] != "A shop." || out["can_edit"] != false || out["project"] != "App" {
		t.Errorf("read: %v", out)
	}
	if out := contextResult(t, contextCall(tl, sessMain, Args{})); out["can_edit"] != true {
		t.Errorf("main session's read: %v", out)
	}
	res := contextCall(tl, sessCaller, Args{"context": "Taken over."})
	if !isError(res) || text(res) != "project_context failed: only the main session of project 'App' (App) can change its context: propose the change to it with send_message" {
		t.Errorf("not main: %s", text(res))
	}
	if app, _ := live.Project(projApp); *app.Context != "A shop." || len(*heard) != 0 {
		t.Errorf("changed by another session: %q, heard %v", *app.Context, *heard)
	}
	// A project without a main session.
	live.update(sessCaller, func(s *koewire.Session) { p := projOther; s.ProjectID = &p })
	if res := contextCall(tl, sessCaller, Args{"context": "x"}); !isError(res) || !strings.Contains(text(res), "has none: propose the change to Koe") {
		t.Errorf("no main session: %s", text(res))
	}
	live.update(sessCaller, func(s *koewire.Session) { s.ProjectID = nil })
	if res := contextCall(tl, sessCaller, Args{}); !isError(res) || !strings.Contains(text(res), "not in a project") {
		t.Errorf("no project: %s", text(res))
	}
	if res := contextCall(tl, "", Args{"context": "x"}); !isError(res) {
		t.Errorf("no session: %s", text(res))
	}
	// The MCP server lets each role call what it sees: Koe changes a
	// project's context with update_project.
	if _, ok := catalog.LookupForRole(catalog.RoleOrchestrator, "project_context"); ok {
		t.Error("Koe may call project_context")
	}
	if _, ok := catalog.LookupForRole(catalog.RoleStandard, "project_context"); !ok {
		t.Error("a session may not call project_context")
	}
	if app, _ := live.Project(projApp); *app.Context != "A shop." || len(*heard) != 0 {
		t.Errorf("changed: %q, heard %v", *app.Context, *heard)
	}
}

func TestKoeCreatesAndRenamesAProjectWithItsMainSession(t *testing.T) {
	tl, live, _ := newContextTools(t)
	koe := Call{Ctx: context.Background(), Session: sessCaller, Role: catalog.RoleOrchestrator}
	root := t.TempDir()
	created := contextResult(t, tl.Run(koe, "create_project", Args{"name": "Docs", "root": root, "context": "Draft"}))
	id, _ := created["id"].(string)
	p, ok := live.Project(id)
	if !ok || p.MainSessionID == nil || p.Context == nil || *p.Context != "Draft" || p.RootDirectory == nil || *p.RootDirectory != root {
		t.Fatalf("created: %+v, project: %+v", created, p)
	}
	main := *p.MainSessionID
	move := tl.Run(koe, "update_project", Args{"project": id, "root": t.TempDir(), "name": "Moved", "context": "Changed"})
	if !isError(move) {
		t.Fatalf("accepted a move of the main session: %s", text(move))
	}
	if got, ok := live.Project(id); !ok || got.Name != "Docs" || got.Context == nil || *got.Context != "Draft" || got.RootDirectory == nil || *got.RootDirectory != root {
		t.Fatalf("refused move changed the project: %+v", got)
	}
	updated := contextResult(t, tl.Run(koe, "update_project", Args{"project": "docs", "name": "Guide", "color": "Blue", "icon": "leaf", "context": "Ready"}))
	if updated["id"] != id || updated["color"] != "blue" || updated["icon"] != "leaf" {
		t.Fatalf("update: %+v", updated)
	}
	p, ok = live.Project(id)
	if !ok || p.Name != "Guide" || p.Context == nil || *p.Context != "Ready" || p.MainSessionID == nil || *p.MainSessionID != main {
		t.Fatalf("updated project: %+v", p)
	}
	if s, ok := live.Session(main); !ok || s.Name != "Guide" || s.FullPath != root || s.ProjectID == nil || *s.ProjectID != id {
		t.Fatalf("main session: %+v", s)
	}
}
