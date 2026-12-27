// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// The knowledge tool on the engine's knowledge store. Only Koe, the
// orchestrator, writes or deletes a global entry; its role is the one found
// by ancestry, never the call's.

// knowledgeActions are the tool's actions, in the order the texts list them.
var knowledgeActions = []string{"list", "search", "read", "save", "delete"}

// knowledgeScopes is where a knowledge call works: the scope a write goes
// to, the scopes reads look in, and the project when there is one.
type knowledgeScopes struct {
	primary knowledge.Scope
	all     []knowledge.Scope
	project *koewire.Project
}

func (t *Tools) addKnowledgeTools() {
	t.funcs["knowledge"] = tool("knowledge", toolSpec{
		failed: func(args Args) string { return "knowledge " + args.str("action") + " failed: " },
	}, t.knowledgeTool)
}

// knowledgeTool runs the knowledge tool.
func (t *Tools) knowledgeTool(c Call, args Args) (*koewire.McpCallResult, error) {
	action := args.str("action")
	if !slices.Contains(knowledgeActions, action) {
		return nil, bareFailure("knowledge: `action` must be one of " + strings.Join(knowledgeActions, ", "))
	}
	res, err := t.knowledgeAction(c, action, args)
	if err != nil {
		return nil, err
	}
	// The body reads better as text than as an escaped JSON string.
	body, hasBody := res["body"].(string)
	delete(res, "body")
	text := jsonText(res)
	if hasBody {
		text += "\n\n" + body
	}
	return Text(text), nil
}

// knowledgeAction runs one action and returns its response, or its error
// text.
func (t *Tools) knowledgeAction(c Call, action string, args Args) (map[string]any, error) {
	store := t.deps.Knowledge
	if store == nil || t.deps.Sessions == nil {
		return nil, toolFailure("the knowledge base is not available")
	}
	scopes, failure := t.knowledgeScopes(c.Session, args)
	if failure != "" {
		return nil, toolFailure(failure)
	}
	switch action {
	case "list":
		kind := koewire.KnowledgeKind(args.str("kind"))
		tag := strings.ToLower(strings.TrimSpace(args.str("tag")))
		entries := []map[string]any{}
		for _, sc := range scopes.all {
			list, err := store.List(sc)
			if err != nil {
				continue
			}
			for _, e := range list {
				if kind.Known() && e.Kind != kind {
					continue
				}
				if tag != "" && !slices.Contains(e.Tags, tag) {
					continue
				}
				entries = append(entries, knowledgeSummary(e, sc))
			}
		}
		res := map[string]any{"entries": entries}
		if scopes.project != nil {
			res["project"] = scopes.project.Name
		}
		return res, nil

	case "search":
		query := strings.TrimSpace(args.str("query"))
		if query == "" {
			return nil, toolFailure("missing `query`")
		}
		hits, err := store.Search(query, scopes.all, knowledge.DefaultSearchLimit)
		if err != nil {
			return nil, err
		}
		results := []map[string]any{}
		for _, h := range hits {
			summary := knowledgeSummary(h.Entry, knowledge.ScopeOf(h.Scope, h.ProjectID))
			if h.Snippet != nil {
				summary["snippet"] = *h.Snippet
			}
			results = append(results, summary)
		}
		return map[string]any{"results": results}, nil

	case "read":
		sc, e, ok := t.findKnowledgeEntry(args, scopes.all)
		if !ok {
			return nil, toolFailure(knowledgeNotFound(args.str("entry")))
		}
		doc, err := store.Get(sc, e.ID)
		if err != nil {
			return nil, err
		}
		res := knowledgeSummary(doc.Entry, sc)
		res["folder"] = doc.Folder
		if len(doc.Files) > 0 {
			res["files"] = doc.Files
		}
		res["body"] = doc.Body
		return res, nil

	case "save":
		return t.saveKnowledge(c, args, scopes)

	case "delete":
		sc, e, ok := t.findKnowledgeEntry(args, scopes.all)
		if !ok {
			return nil, toolFailure(knowledgeNotFound(args.str("entry")))
		}
		if sc.Kind == koewire.KnowledgeScopeGlobal && c.Role != catalog.RoleOrchestrator {
			return nil, toolFailure("global entries can only be deleted from the Koe session or the app")
		}
		if err := store.Delete(sc, e.ID); err != nil {
			t.log.Warn("knowledge delete", "session", c.Session, "entry", e.ID, "err", err)
			return nil, err
		}
		return map[string]any{"success": true, "deleted": e.Slug}, nil
	}
	return nil, toolFailure("unknown action: " + action)
}

// saveKnowledge is the tool's save action.
func (t *Tools) saveKnowledge(c Call, args Args, scopes knowledgeScopes) (map[string]any, error) {
	edits, err := textEdits(args, "body")
	if err != nil {
		return nil, err
	}
	sc := scopes.primary
	var existing *koewire.KnowledgeEntry
	ref := strings.TrimSpace(args.str("entry"))
	if ref == "" && edits != nil {
		return nil, toolFailure("`edits` change an existing entry: pass its `entry`")
	}
	if ref != "" {
		found, e, ok := t.findKnowledgeEntry(args, scopes.all)
		if !ok {
			return nil, toolFailure(knowledgeNotFound(ref) + "; omit `entry` to create a new one")
		}
		sc, existing = found, &e
	}
	if sc.Kind == koewire.KnowledgeScopeGlobal && c.Role != catalog.RoleOrchestrator {
		return nil, toolFailure(`global entries can only be written from the Koe session; save it in the project (scope "project") or suggest the user saves it from Koe`)
	}

	var d knowledge.Draft
	if existing != nil {
		d.ID = existing.ID
	}
	if raw, ok := args.strOK("kind"); ok {
		kind := koewire.KnowledgeKind(strings.ToLower(raw))
		if !kind.Known() {
			return nil, toolFailure(fmt.Sprintf("invalid `kind` '%s': use \"procedure\" or \"note\"", raw))
		}
		d.Kind = &kind
	}
	d.Title = args.optStr("title")
	d.Description = args.optStr("description")
	d.Body = args.optStr("body")
	d.BodyEdits = edits["body"]
	d.Slug = args.optStr("slug")
	switch tags := args["tags"].(type) {
	case []any:
		d.Tags = []string{}
		for _, tag := range tags {
			if s, ok := tag.(string); ok {
				d.Tags = append(d.Tags, s)
			}
		}
	case []string:
		d.Tags = tags
	case string:
		d.Tags = strings.Split(tags, ",")
	}

	entry, err := t.deps.Knowledge.Save(sc, d, t.knowledgeAuthor(c))
	if err != nil {
		if !errors.Is(err, knowledge.ErrNotFound) && !isKnowledgeInputError(err) && !textedit.IsInputError(err) {
			t.log.Warn("knowledge save", "session", c.Session, "err", err)
		}
		return nil, err
	}
	res := map[string]any{
		"success": true,
		"created": existing == nil,
		"entry":   knowledgeSummary(entry, sc),
	}
	if entry.Kind == koewire.KnowledgeKindProcedure {
		res["note"] = "available as the skill `" + string(sc.Kind) + ":" + entry.Slug +
			"` to sessions launched from now on; this session may only see it after a restart"
	}
	return res, nil
}

// knowledgeAuthor is who writes an entry through the tool: Koe as the
// orchestrator, any other session by its name.
func (t *Tools) knowledgeAuthor(c Call) knowledge.Author {
	if c.Role == catalog.RoleOrchestrator {
		return knowledge.Author{Kind: koewire.KnowledgeAuthorOrchestrator}
	}
	author := knowledge.Author{Kind: koewire.KnowledgeAuthorSession, Session: "agent"}
	if s, ok := t.deps.Sessions.Session(c.Session); ok && s.Name != "" {
		author.Session = s.Name
	}
	return author
}

// knowledgeScopes are the scopes a call works on: without `scope`, the
// project (when the call names one or the session has one) and then global.
func (t *Tools) knowledgeScopes(sessionID string, args Args) (knowledgeScopes, string) {
	switch requested := strings.ToLower(strings.TrimSpace(args.str("scope"))); requested {
	case "global":
		return knowledgeScopes{primary: knowledge.Global(), all: []knowledge.Scope{knowledge.Global()}}, ""
	case "project":
		p, failure := t.resolveProject(sessionID, args.str("project"))
		if failure != "" {
			return knowledgeScopes{}, failure
		}
		sc := knowledge.Project(p.ID)
		return knowledgeScopes{primary: sc, all: []knowledge.Scope{sc}, project: &p}, ""
	case "":
		if p, failure := t.resolveProject(sessionID, args.str("project")); failure == "" {
			sc := knowledge.Project(p.ID)
			return knowledgeScopes{primary: sc, all: []knowledge.Scope{sc, knowledge.Global()}, project: &p}, ""
		}
		if query := args.str("project"); query != "" {
			return knowledgeScopes{}, "project '" + query + "' not found (use UUID or exact name)"
		}
		return knowledgeScopes{primary: knowledge.Global(), all: []knowledge.Scope{knowledge.Global()}}, ""
	default:
		return knowledgeScopes{}, fmt.Sprintf("invalid `scope` '%s': use \"project\" or \"global\"", requested)
	}
}

// findKnowledgeEntry finds the entry `entry` names: a UUID or a slug,
// optionally prefixed with its scope ("project:slug", "global:slug").
func (t *Tools) findKnowledgeEntry(args Args, scopes []knowledge.Scope) (knowledge.Scope, koewire.KnowledgeEntry, bool) {
	ref, ok := args.strOK("entry")
	if !ok {
		return knowledge.Scope{}, koewire.KnowledgeEntry{}, false
	}
	if prefix, rest, found := strings.Cut(ref, ":"); found {
		for _, sc := range scopes {
			if string(sc.Kind) == strings.ToLower(prefix) {
				return t.deps.Knowledge.Find(rest, []knowledge.Scope{sc})
			}
		}
	}
	return t.deps.Knowledge.Find(ref, scopes)
}

// knowledgeSummary is what the tools tell of an entry, without its body.
func knowledgeSummary(e koewire.KnowledgeEntry, sc knowledge.Scope) map[string]any {
	s := map[string]any{
		"id":          e.ID,
		"scope":       string(sc.Kind),
		"slug":        e.Slug,
		"kind":        string(e.Kind),
		"title":       e.Title,
		"description": e.Description,
		"updated_at":  isoTime(e.UpdatedAt),
		"reviewed":    e.Reviewed,
	}
	if len(e.Tags) > 0 {
		s["tags"] = e.Tags
	}
	if e.Kind == koewire.KnowledgeKindProcedure {
		s["skill"] = string(sc.Kind) + ":" + e.Slug
	}
	return s
}

// knowledgeNotFound is the message for an entry that does not exist.
func knowledgeNotFound(ref string) string {
	return "knowledge entry '" + ref + "' not found"
}

// isKnowledgeInputError reports whether err is the caller's (a missing
// field, a bad slug), not the engine's.
func isKnowledgeInputError(err error) bool {
	for _, e := range []error{knowledge.ErrTitleRequired, knowledge.ErrSummaryRequired, knowledge.ErrBodyRequired,
		knowledge.ErrKindRequired, knowledge.ErrInvalidSlug, knowledge.ErrSlugTaken} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
