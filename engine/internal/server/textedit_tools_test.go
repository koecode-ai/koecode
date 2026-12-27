// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The partial edits (`edits`: field, old_string, new_string, replace_all)
// of the text tools on the real stores: knowledge save's body,
// project_context and update_project's context. Each keeps what the whole
// write does around it (who may write, the author and review mark, the
// autonomy log), and a refused edit changes nothing. update_task's and the
// plan tools' are in internal/mcp/tools, with their stores.

import (
	"context"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/mcp/catalog"
	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/wire/koewire"
)

// edits is an `edits` argument of one edit of field.
func edits(field, old, repl string, more ...mcptools.Args) []any {
	out := []any{map[string]any{"field": field, "old_string": old, "new_string": repl}}
	for _, m := range more {
		out = append(out, map[string]any(m))
	}
	return out
}

// asStd runs a tool as the fixture's standard session.
func (f *koeToolFixture) asStd(name string, args mcptools.Args) *koewire.McpCallResult {
	return f.tools.Run(mcptools.Call{Ctx: context.Background(), Role: catalog.RoleStandard, Session: f.std}, name, args)
}

func TestKnowledgeEditTool(t *testing.T) {
	f := newKoeToolFixture(t)
	global := knowledge.Global()
	saved := wantJSON(t, f.asKoe("knowledge", mcptools.Args{"action": "save", "scope": "global", "kind": "procedure",
		"title": "Release", "description": "How to release", "body": "1. Tag it.\n2. Push the tag.\n3. Push the tag again."}))
	slug := saved["entry"].(map[string]any)["slug"].(string)
	if _, err := f.knowledge.MarkReviewed(global, saved["entry"].(map[string]any)["id"].(string)); err != nil {
		t.Fatal(err)
	}
	body := func() string {
		t.Helper()
		_, e, ok := f.knowledge.Find(slug, []knowledge.Scope{global})
		if !ok {
			t.Fatal("entry gone")
		}
		doc, err := f.knowledge.Get(global, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		return doc.Body
	}
	before := body()

	// Refusals, each with its reason, and nothing changed.
	for _, c := range []struct {
		name string
		call func(string, mcptools.Args) *koewire.McpCallResult
		args mcptools.Args
		want string
	}{
		{"not Koe on a global entry", f.asStd, mcptools.Args{"entry": slug, "edits": edits("body", "Tag it", "Tag")},
			"knowledge save failed: global entries can only be written from the Koe session; save it in the project (scope \"project\") or suggest the user saves it from Koe"},
		{"absent", f.asKoe, mcptools.Args{"entry": slug, "edits": edits("body", "Sign it", "x")},
			"knowledge save failed: old_string was not found in the current text: read it again and copy the text to replace exactly, with its spaces and line breaks"},
		{"repeated", f.asKoe, mcptools.Args{"entry": slug, "edits": edits("body", "Push the tag", "x")},
			"knowledge save failed: old_string is not unique: it appears 2 times; include more of the text around it so it matches once, or pass replace_all to replace every occurrence"},
		{"empty old_string, second edit", f.asKoe, mcptools.Args{"entry": slug, "title": "Renamed", "edits": edits("body", "Tag it", "Tag", mcptools.Args{"old_string": "", "new_string": "x"})},
			"knowledge save failed: edit 2 of 2: old_string is empty: pass the exact text to replace"},
		{"no new_string", f.asKoe, mcptools.Args{"entry": slug, "edits": []any{map[string]any{"old_string": "Tag it"}}},
			"knowledge save failed: edit 1: it needs both `old_string` (the exact text to replace) and `new_string` (its replacement)"},
		{"another field", f.asKoe, mcptools.Args{"entry": slug, "edits": edits("title", "Release", "x")},
			"knowledge save failed: edit 1: `field` must be \"body\""},
		{"not a list", f.asKoe, mcptools.Args{"entry": slug, "edits": "Tag it"},
			"knowledge save failed: `edits` must be a list of {field, old_string, new_string, replace_all?}"},
		{"body too", f.asKoe, mcptools.Args{"entry": slug, "body": "all", "edits": edits("body", "Tag it", "x")},
			"knowledge save failed: pass `body` whole or change it with `edits`, not both"},
		{"no entry", f.asKoe, mcptools.Args{"scope": "global", "kind": "note", "title": "T", "description": "D", "edits": edits("body", "Tag it", "x")},
			"knowledge save failed: `edits` change an existing entry: pass its `entry`"},
		{"another project's entry", f.asKoe, mcptools.Args{"entry": "project:" + slug, "scope": "global", "edits": edits("body", "Tag it", "x")},
			"knowledge save failed: knowledge entry 'project:" + slug + "' not found; omit `entry` to create a new one"},
	} {
		args := mcptools.Args{"action": "save"}
		for k, v := range c.args {
			args[k] = v
		}
		got, failed := toolText(c.call("knowledge", args))
		if !failed || got != c.want {
			t.Errorf("%s: got %q (failed %v), want %q", c.name, got, failed, c.want)
		}
	}
	if got := body(); got != before {
		t.Fatalf("a refused edit changed the body: %q", got)
	}
	if list, _ := f.knowledge.List(global); len(list) != 1 || list[0].Title != "Release" {
		t.Fatalf("a refused edit changed the entry: %+v", list)
	}

	// Koe's edits, in order, the field omitted where it is the only one;
	// the entry is Koe's and waits for the user's review again.
	res := wantJSON(t, f.asKoe("knowledge", mcptools.Args{"action": "save", "entry": "global:" + slug, "edits": []any{
		map[string]any{"old_string": "Tag it.", "new_string": "Tag it (vX.Y.Z)."},
		map[string]any{"field": "body", "old_string": "Push the tag", "new_string": "Push the tag to origin", "replace_all": true},
	}}))
	entry := res["entry"].(map[string]any)
	if res["success"] != true || res["created"] != false || entry["reviewed"] != false || entry["slug"] != slug {
		t.Fatalf("edit: %v", res)
	}
	if _, ok := res["body"]; ok {
		t.Error("the answer sends the body back")
	}
	if got := body(); got != "1. Tag it (vX.Y.Z).\n2. Push the tag to origin.\n3. Push the tag to origin again." {
		t.Fatalf("body = %q", got)
	}
	if list, _ := f.knowledge.List(global); len(list) != 1 || list[0].Author != koewire.KnowledgeAuthorOrchestrator || list[0].Reviewed {
		t.Fatalf("entry: %+v", list)
	}
	if hits, _ := f.knowledge.Search("origin", []knowledge.Scope{global}, 0); len(hits) != 1 {
		t.Fatalf("search after the edit: %+v", hits)
	}
}

// project_context's edit: the main session only, heard with the whole text
// before and after, as a whole write; the answer does not send the text
// back. update_project's: Koe's, refused before anything changes when it
// does not fit.
func TestProjectContextEditTools(t *testing.T) {
	f := newKoeToolFixture(t)
	var heard []autonomy.LogProjectContextChange
	f.tools = mcptools.New(mcptools.Deps{
		Sessions: f.m, Lifecycle: f.m, Organizer: f.m, Knowledge: f.knowledge, Chats: f.m,
		SessionRole: func(id string) catalog.Role {
			if f.m.IsOrchestrator(id) {
				return catalog.RoleOrchestrator
			}
			return catalog.RoleStandard
		},
		ContextChanged: func(c autonomy.LogProjectContextChange) { heard = append(heard, c) },
	})
	created := wantJSON(t, f.asKoe("create_project", mcptools.Args{"name": "App", "root": t.TempDir(), "context": "A voice app.\nThe engine is in Go."}))
	pid := created["id"].(string)
	if err := f.m.MoveSession(f.std, pid); err != nil {
		t.Fatal(err)
	}
	context := func() string {
		p, _ := f.m.Project(pid)
		if p.Context == nil {
			return ""
		}
		return *p.Context
	}

	// Not the main session yet: refused, as a whole write.
	wantFail(t, f.asStd("project_context", mcptools.Args{"edits": edits("context", "Go", "Rust")}),
		"project_context failed: only the main session of project 'App' (App) can change its context: propose the change to it with send_message")
	if err := f.m.UpdateProject(pid, func(p *koewire.Project) { p.MainSessionID = &f.std }); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args mcptools.Args
		want string
	}{
		{mcptools.Args{"edits": edits("context", "Swift", "Go")}, "project_context failed: old_string was not found in the current text: read it again and copy the text to replace exactly, with its spaces and line breaks"},
		{mcptools.Args{"context": "whole", "edits": edits("context", "Go", "Rust")}, "project_context failed: pass `context` whole or change it with `edits`, not both"},
		{mcptools.Args{"edits": []any{map[string]any{"new_string": "Rust"}}}, "project_context failed: edit 1: it needs both `old_string` (the exact text to replace) and `new_string` (its replacement)"},
		{mcptools.Args{"edits": edits("context", "A voice", strings.Repeat("ñ", 8000))}, "project_context failed: the edited text is too large: the context would have more than 8000 characters"},
	} {
		wantFail(t, f.asStd("project_context", c.args), c.want)
	}
	if got := context(); got != "A voice app.\nThe engine is in Go." || len(heard) != 0 {
		t.Fatalf("a refused edit changed the context: %q, heard %v", got, heard)
	}

	res := wantJSON(t, f.asStd("project_context", mcptools.Args{"edits": []any{map[string]any{"old_string": "in Go.", "new_string": "in Go, and open source."}}}))
	if res["changed"] != true || res["project"] != "App" {
		t.Fatalf("edit: %v", res)
	}
	if _, ok := res["context"]; ok {
		t.Error("the answer sends the context back")
	}
	after := "A voice app.\nThe engine is in Go, and open source."
	if context() != after || len(heard) != 1 || heard[0].Before != "A voice app.\nThe engine is in Go." || heard[0].After != after || heard[0].SessionID != f.std {
		t.Fatalf("context %q, heard %+v", context(), heard)
	}
	if p, _ := f.m.Project(pid); p.ContextUpdatedBy == nil || *p.ContextUpdatedBy != "session" {
		t.Errorf("author: %+v", p.ContextUpdatedBy)
	}

	// update_project: an edit that does not fit refuses the whole call, the
	// new name included.
	wantFail(t, f.asKoe("update_project", mcptools.Args{"project": "App", "name": "Renamed", "edits": edits("context", "closed source", "x")}),
		"update_project failed: old_string was not found in the current text: read it again and copy the text to replace exactly, with its spaces and line breaks")
	if p, _ := f.m.Project(pid); p.Name != "App" {
		t.Fatalf("a refused edit renamed the project: %q", p.Name)
	}
	res = wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": "App", "name": "Voice", "edits": edits("context", "open source", "GPLv3")}))
	if res["name"] != "Voice" || res["has_context"] != true {
		t.Fatalf("update_project: %v", res)
	}
	if p, _ := f.m.Project(pid); context() != "A voice app.\nThe engine is in Go, and GPLv3." || *p.ContextUpdatedBy != "orchestrator" {
		t.Fatalf("after update_project: %q by %v", context(), p.ContextUpdatedBy)
	}
}
