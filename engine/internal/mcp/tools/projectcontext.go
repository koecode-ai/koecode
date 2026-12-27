// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"fmt"
	"strings"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// project_context: a session reads its own project's context, and the
// project's main session changes it, whole or with `edits`. The project is
// always the caller's,
// found from the calling session the engine resolved, never an argument,
// and the tool writes nothing but the context. A change goes to the user's
// log with the text before and after and wakes Koe (Deps.ContextChanged),
// who keeps the projects' context and trims it if it bloats.

// The refusals, worded for the agent.
const (
	contextNoSession = "this tool is for a session of a project"
	contextNoProject = "this session is not in a project, so it has no project context"
	// contextNotMain: the project's name and its main session's name.
	contextNotMain = "only the main session of project '%s' (%s) can change its context: propose the change to it with send_message"
	contextNoMain  = "only the main session of project '%s' can change its context, and it has none: propose the change to Koe with send_message"
)

func (t *Tools) projectContext(c Call, a orgArgs, edits fieldEdits) (map[string]any, error) {
	if c.Session == "" {
		return nil, toolFailure(contextNoSession)
	}
	caller, ok := t.deps.Sessions.Session(c.Session)
	if !ok {
		return nil, toolFailure(contextNoSession)
	}
	if caller.ProjectID == nil {
		return nil, toolFailure(contextNoProject)
	}
	project, ok := t.deps.Sessions.Project(*caller.ProjectID)
	if !ok {
		return nil, toolFailure(contextNoProject)
	}
	isMain := project.MainSessionID != nil && ids.Norm(*project.MainSessionID) == ids.Norm(caller.ID)
	text, write := a["context"]
	contextEdits := edits["context"]
	if !write && contextEdits == nil {
		return map[string]any{
			"project":  project.Name,
			"context":  contextText(project),
			"can_edit": isMain,
		}, nil
	}
	if !isMain {
		if main, ok := t.mainSession(project); ok {
			return nil, toolFailure(fmt.Sprintf(contextNotMain, project.Name, main.Name))
		}
		return nil, toolFailure(fmt.Sprintf(contextNoMain, project.Name))
	}
	before := contextText(project)
	by, bySession := t.contextAuthor(c)
	var updated koewire.Project
	var err error
	if contextEdits != nil {
		updated, err = t.deps.Organizer.EditProjectContext(project.ID, contextEdits, by, bySession)
	} else {
		if strings.EqualFold(text, "none") {
			text = ""
		}
		updated, err = t.deps.Organizer.SetProjectContext(project.ID, text, by, bySession)
	}
	if err != nil {
		return nil, err
	}
	after := contextText(updated)
	changed := after != before
	if changed && t.deps.ContextChanged != nil {
		t.deps.ContextChanged(autonomy.LogProjectContextChange{
			ProjectID: project.ID, ProjectName: updated.Name,
			SessionID: ids.Norm(caller.ID), SessionName: caller.Name,
			Before: before, After: after,
		})
	}
	if contextEdits != nil {
		// The agent has the text it edited: the answer does not send it back.
		return map[string]any{
			"success": true,
			"project": updated.Name,
			"changed": changed,
		}, nil
	}
	return map[string]any{
		"success": true,
		"project": updated.Name,
		"changed": changed,
		"context": after,
	}, nil
}

// contextText is a project's context, "" when it has none.
func contextText(p koewire.Project) string {
	if p.Context == nil {
		return ""
	}
	return *p.Context
}
