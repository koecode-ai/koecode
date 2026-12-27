// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/wire/koewire"
)

func newKnowledgeTools(t *testing.T) (*Tools, *knowledge.Store, *recorder) {
	t.Helper()
	shop := projShop
	fs := &fakeSessions{
		sessions: []koewire.Session{
			{ID: sesWeb, Name: "web", ProjectID: &shop},
			{ID: sesLoose, Name: "loose"},
		},
		projects: []koewire.Project{{ID: projShop, Name: "Shop"}, {ID: projDocs, Name: "Shop docs"}},
	}
	rec := &recorder{}
	store, err := knowledge.Open(knowledge.Config{Dir: t.TempDir(), Publisher: rec,
		ProjectExists: func(id string) bool { _, ok := fs.Project(id); return ok }})
	if err != nil {
		t.Fatal(err)
	}
	return New(Deps{Sessions: fs, Knowledge: store}), store, rec
}

// knowledgeJSON splits a knowledge result into its JSON and the body after
// it.
func knowledgeJSON(t *testing.T, text string) (map[string]any, string) {
	t.Helper()
	head, body, _ := strings.Cut(text, "\n\n")
	var out map[string]any
	if err := json.Unmarshal([]byte(head), &out); err != nil {
		t.Fatalf("knowledge result %q: %v", text, err)
	}
	return out, body
}

// TestKnowledgeTool is the knowledge tool: save in the session's project
// (published to the project), list, search, read with the body after the JSON,
// delete, and its errors, among them the global scope that only Koe's session
// writes.
func TestKnowledgeTool(t *testing.T) {
	tl, store, rec := newKnowledgeTools(t)
	run := func(session string, args Args) (string, bool) {
		t.Helper()
		return resultText(t, tl.Run(Call{Session: session}, "knowledge", args))
	}

	text, isErr := run(sesWeb, Args{"action": "save", "kind": "Procedure", "title": "Deploy the shop",
		"description": "When deploying", "body": "1. Build\n2. Ship", "tags": []any{"Ops", "deploy"}})
	if isErr {
		t.Fatalf("save: %q", text)
	}
	saved, _ := knowledgeJSON(t, text)
	entry := saved["entry"].(map[string]any)
	if saved["success"] != true || saved["created"] != true || entry["scope"] != "project" || entry["slug"] != "deploy-the-shop" ||
		entry["skill"] != "project:deploy-the-shop" || entry["reviewed"] != false || entry["kind"] != "procedure" ||
		!strings.HasSuffix(entry["updated_at"].(string), "Z") ||
		saved["note"] != "available as the skill `project:deploy-the-shop` to sessions launched from now on; this session may only see it after a restart" {
		t.Fatalf("save: %v", saved)
	}
	frames := rec.projectFrames(projShop)
	if len(frames) != 1 {
		t.Fatalf("frames of the project: %v", frames)
	}
	up, ok := frames[0].(*koewire.KnowledgeUpsert)
	if !ok || up.Entry.Author != koewire.KnowledgeAuthorSession || up.Entry.AuthorSession == nil || *up.Entry.AuthorSession != "web" {
		t.Fatalf("knowledge.upsert: %+v", frames[0])
	}
	// A note, by changing nothing but its body.
	if text, isErr := run(sesWeb, Args{"action": "save", "kind": "note", "title": "Prices", "description": "Price rules",
		"body": "VAT included", "tags": "pricing, Ops"}); isErr {
		t.Fatalf("save note: %q", text)
	}
	if text, isErr := run(sesWeb, Args{"action": "save", "entry": "project:prices", "body": "VAT excluded"}); isErr {
		t.Fatalf("update: %q", text)
	} else if res, _ := knowledgeJSON(t, text); res["created"] != false || res["note"] != nil {
		t.Fatalf("update: %v", res)
	}

	text, _ = run(sesWeb, Args{"action": "list"})
	list, _ := knowledgeJSON(t, text)
	if entries := list["entries"].([]any); len(entries) != 2 || list["project"] != "Shop" {
		t.Fatalf("list: %v", list)
	}
	text, _ = run(sesWeb, Args{"action": "list", "kind": "note", "tag": " OPS "})
	if list, _ := knowledgeJSON(t, text); len(list["entries"].([]any)) != 1 {
		t.Fatalf("list note/ops: %v", list)
	}
	text, _ = run(sesWeb, Args{"action": "search", "query": "excluded"})
	if res, _ := knowledgeJSON(t, text); len(res["results"].([]any)) != 1 || res["results"].([]any)[0].(map[string]any)["slug"] != "prices" {
		t.Fatalf("search: %v", res)
	}

	text, isErr = run(sesWeb, Args{"action": "read", "entry": "deploy-the-shop"})
	doc, body := knowledgeJSON(t, text)
	if isErr || body != "1. Build\n2. Ship" || doc["folder"] == nil || doc["body"] != nil || doc["slug"] != "deploy-the-shop" {
		t.Fatalf("read: %q", text)
	}

	// The session without a project only sees the global scope.
	text, _ = run(sesLoose, Args{"action": "list"})
	if list, _ := knowledgeJSON(t, text); len(list["entries"].([]any)) != 0 || list["project"] != nil {
		t.Fatalf("loose list: %v", list)
	}
	text, _ = run(sesLoose, Args{"action": "list", "project": "Shop"})
	if list, _ := knowledgeJSON(t, text); len(list["entries"].([]any)) != 2 {
		t.Fatalf("loose list of Shop: %v", list)
	}

	if text, isErr := run(sesWeb, Args{"action": "delete", "entry": "prices"}); isErr {
		t.Fatalf("delete: %q", text)
	} else if res, _ := knowledgeJSON(t, text); res["deleted"] != "prices" || res["success"] != true {
		t.Fatalf("delete: %v", res)
	}
	if _, ok := rec.projectFrames(projShop)[3].(*koewire.KnowledgeRemoved); !ok {
		t.Fatalf("no knowledge.removed: %v", rec.projectFrames(projShop))
	}

	// A global entry (saved by the user) is read, but not written or
	// deleted, from a session.
	if _, err := store.Save(knowledge.Global(), knowledge.Draft{Kind: ptrTo(koewire.KnowledgeKindNote), Title: ptrTo("Style"),
		Description: ptrTo("House style"), Body: ptrTo("Short sentences")}, knowledge.User); err != nil {
		t.Fatal(err)
	}
	if text, isErr := run(sesWeb, Args{"action": "read", "entry": "global:style"}); isErr || !strings.HasSuffix(text, "\n\nShort sentences") {
		t.Fatalf("read global: %q", text)
	}

	for _, c := range []struct {
		session string
		args    Args
		want    string
	}{
		{sesWeb, Args{"action": "rename"}, "knowledge: `action` must be one of list, search, read, save, delete"},
		{sesWeb, Args{"action": "search", "query": "  "}, "knowledge search failed: missing `query`"},
		{sesWeb, Args{"action": "read", "entry": "nope"}, "knowledge read failed: knowledge entry 'nope' not found"},
		{sesWeb, Args{"action": "delete", "entry": "style"}, "knowledge delete failed: global entries can only be deleted from the Koe session or the app"},
		{sesWeb, Args{"action": "save", "entry": "global:style", "body": "x"}, `knowledge save failed: global entries can only be written from the Koe session; save it in the project (scope "project") or suggest the user saves it from Koe`},
		{sesLoose, Args{"action": "save", "kind": "note", "title": "x", "description": "y", "body": "z"}, `knowledge save failed: global entries can only be written from the Koe session; save it in the project (scope "project") or suggest the user saves it from Koe`},
		{sesWeb, Args{"action": "save", "entry": "nope", "body": "x"}, "knowledge save failed: knowledge entry 'nope' not found; omit `entry` to create a new one"},
		{sesWeb, Args{"action": "save", "kind": "howto", "title": "x"}, "knowledge save failed: invalid `kind` 'howto': use \"procedure\" or \"note\""},
		{sesWeb, Args{"action": "save", "kind": "note", "title": "x", "description": "y"}, "knowledge save failed: `body` is required when creating an entry"},
		{sesWeb, Args{"action": "list", "scope": "team"}, "knowledge list failed: invalid `scope` 'team': use \"project\" or \"global\""},
		{sesLoose, Args{"action": "list", "scope": "project"}, "knowledge list failed: this session has no project; pass `project` (UUID or exact name)"},
		{sesWeb, Args{"action": "list", "project": "Sho"}, "knowledge list failed: project 'Sho' not found (use UUID or exact name)"},
	} {
		if text, isErr := run(c.session, c.args); !isErr || text != c.want {
			t.Errorf("%v: %q %v, want %q", c.args, text, isErr, c.want)
		}
	}
}
