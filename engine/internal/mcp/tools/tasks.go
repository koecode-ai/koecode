// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"errors"
	"strings"

	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// The task tools on the engine's task store.

func (t *Tools) addTaskTools() {
	ready := func() bool { return t.deps.Tasks != nil && t.deps.Sessions != nil }
	t.funcs["list_tasks"] = tool("list_tasks", toolSpec{
		unavailable: unless("session not found", ready), failed: heading("Failed to list tasks: "),
	}, t.listTasks)
	t.funcs["create_task"] = tool("create_task", toolSpec{
		required: []string{"title"}, unavailable: unless("failed to create task", ready), failed: heading("Failed to create task: "),
	}, t.createTask)
	t.funcs["update_task"] = tool("update_task", toolSpec{
		required: []string{"task_id"}, failed: heading("Failed to update task: "),
	}, t.updateTask)
	t.funcs["delete_task"] = tool("delete_task", toolSpec{
		required: []string{"task_id"}, failed: heading("Failed to delete task: "),
	}, t.deleteTask)
}

// taskNotFound is the failure for a task id that is in no list.
func taskNotFound(id string) error {
	return toolFailure("task " + strings.ToLower(id) + " not found in any project")
}

// listPage is the most tasks one list_tasks answer has: agents read it
// whole, so it is shorter than a client's page.
const listPage = 50

// listTasks gives a page of a list, without the tasks' long texts, or with
// `task_id` one task whole. The list is an explicit `area`'s; then `all` or
// another project shows everything; otherwise the caller's own view (its
// area and the general tasks).
func (t *Tools) listTasks(c Call, args Args) (*koewire.McpCallResult, error) {
	if id := args.str("task_id"); id != "" {
		return t.wholeTask(c, id)
	}
	scope, caller, failure := t.resolveTaskScope(c.Session, args.str("project"))
	if failure != "" {
		return nil, toolFailure(failure)
	}
	q := tasks.PageQuery{Cursor: args.str("cursor"), Limit: listPage, Budget: c.Budget}
	if area, ok := args.strOK("area"); ok {
		q.Filter.Area = &area
	} else if !args.flag("all") && caller != nil && tasks.ScopeOf(*caller) == scope {
		q.Filter.ViewArea = caller.TaskArea
	}
	if status, ok := taskStatus(args.str("status")); ok {
		q.Filter.Status = &status
	}
	page, err := t.deps.Tasks.Page(scope, q)
	if err != nil {
		t.log.Warn("list_tasks", "session", c.Session, "err", err)
		return nil, toolFailure(err.Error())
	}
	if len(page.Tasks) == 0 {
		return Text("No tasks found."), nil
	}
	out := make([]map[string]any, len(page.Tasks))
	for i, task := range page.Tasks {
		out[i] = taskItem(task)
	}
	text := jsonText(out)
	if page.Cursor != "" {
		text += "\n\nThere are more tasks: call list_tasks again with the same arguments and `cursor` \"" + page.Cursor + "\"."
	}
	return Text(text), nil
}

// wholeTask is the task with id, of any project, with its notes and its
// resolution.
func (t *Tools) wholeTask(c Call, id string) (*koewire.McpCallResult, error) {
	if !ids.IsUUID(id) {
		return nil, toolFailure("invalid task_id")
	}
	_, task, err := t.deps.Tasks.Get(t.callerTaskScope(c.Session), id)
	if err != nil {
		return nil, taskNotFound(id)
	}
	return Text(jsonText(taskItem(task))), nil
}

// taskItem is a task as an agent reads it: whole, or as a list has it
// (tasks.Summary).
func taskItem(task koewire.Task) map[string]any {
	item := map[string]any{
		"id":       task.ID,
		"title":    task.Title,
		"status":   string(task.Status),
		"priority": priorityLabel(task.Priority),
	}
	for key, v := range map[string]*string{
		"area": task.Area, "notes": task.Notes, "resolution": task.Resolution, "resolution_excerpt": task.ResolutionExcerpt,
	} {
		if v != nil {
			item[key] = *v
		}
	}
	if task.HasNotes != nil {
		item["has_notes"] = *task.HasNotes
	}
	return item
}

// updateTask runs update_task: the task is looked for in the caller's list
// first, then in every one. A non-empty `resolution` without `status` marks
// it done; an unknown status is ignored.
func (t *Tools) updateTask(c Call, args Args) (*koewire.McpCallResult, error) {
	id := args.str("task_id")
	if !ids.IsUUID(id) {
		return nil, toolFailure("missing or invalid task_id")
	}
	if t.deps.Tasks == nil {
		return nil, taskNotFound(id)
	}
	edits, err := textEdits(args, "notes", "resolution")
	if err != nil {
		return nil, err
	}
	prefer := t.callerTaskScope(c.Session)
	var ch tasks.Change
	status, hasStatus := args.strOK("status")
	resolution, hasResolution := args.strOK("resolution")
	// A resolution, whole or edited, finishes the task unless the call
	// says otherwise (an edited one is never blank: it exists).
	if !hasStatus && (hasResolution && strings.TrimSpace(resolution) != "" || len(edits["resolution"]) > 0) {
		status, hasStatus = string(koewire.TaskStatusDone), true
	}
	if st, ok := taskStatus(status); hasStatus && ok {
		ch.Status = &st
	}
	if title, ok := args.strOK("title"); ok && strings.TrimSpace(title) != "" {
		ch.Title = &title
	}
	ch.Notes = args.optStr("notes")
	if hasResolution {
		ch.Resolution = &resolution
	}
	ch.NotesEdits, ch.ResolutionEdits = edits["notes"], edits["resolution"]
	if _, ok := args.strOK("priority"); ok {
		prio := priorityArg(args)
		ch.Priority = &prio
	}
	ch.Area = args.optStr("area")
	if _, _, err := t.deps.Tasks.Update(prefer, id, ch); err != nil {
		if errors.Is(err, tasks.ErrNotFound) {
			return nil, taskNotFound(id)
		}
		if !textedit.IsInputError(err) {
			t.log.Warn("update_task", "session", c.Session, "task", id, "err", err)
		}
		return nil, toolFailure(err.Error())
	}
	return Text("Task updated: " + id), nil
}

// deleteTask runs delete_task, wherever the task is.
func (t *Tools) deleteTask(c Call, args Args) (*koewire.McpCallResult, error) {
	id := args.str("task_id")
	if !ids.IsUUID(id) {
		return nil, toolFailure("missing or invalid task_id")
	}
	if t.deps.Tasks == nil {
		return nil, taskNotFound(id)
	}
	where, _, err := t.deps.Tasks.Get(t.callerTaskScope(c.Session), id)
	if err != nil {
		return nil, taskNotFound(id)
	}
	if _, _, err := t.deps.Tasks.Delete(&where, []string{id}); err != nil {
		if errors.Is(err, tasks.ErrNotFound) {
			return nil, taskNotFound(id)
		}
		t.log.Warn("delete_task", "session", c.Session, "task", id, "err", err)
		return nil, toolFailure(err.Error())
	}
	return Text("Task deleted: " + id), nil
}

// callerTaskScope is the calling session's list, nil when it is gone.
func (t *Tools) callerTaskScope(sessionID string) *tasks.Scope {
	if t.deps.Sessions == nil {
		return nil
	}
	s, ok := t.deps.Sessions.Session(sessionID)
	if !ok {
		return nil
	}
	sc := tasks.ScopeOf(s)
	return &sc
}

// taskStatus is the status with this name: false for an unknown one. An
// agent may still say verified, which the store takes as done.
func taskStatus(name string) (koewire.TaskStatus, bool) {
	switch st := koewire.TaskStatus(name); st {
	case koewire.TaskStatusPending, koewire.TaskStatusInProgress, koewire.TaskStatusDone, koewire.TaskStatusVerified:
		return st, true
	}
	return "", false
}

// priorityLabel is a priority as the tools write it.
func priorityLabel(p koewire.TaskPriority) string {
	switch p {
	case koewire.TaskPriorityHigh:
		return "P1"
	case koewire.TaskPriorityMedium:
		return "P2"
	}
	return ""
}

// createTask runs create_task: the task goes to the caller's project (or its
// own list without one), or to `project`; in the caller's area unless `area`
// says another, and only inside its own project.
func (t *Tools) createTask(c Call, args Args) (*koewire.McpCallResult, error) {
	title := args.str("title")
	scope, caller, failure := t.resolveTaskScope(c.Session, args.str("project"))
	if failure != "" {
		return nil, toolFailure(failure)
	}
	in := tasks.NewTask{Title: title, Priority: priorityArg(args), Notes: args.optStr("notes")}
	if area, ok := args.strOK("area"); ok {
		in.Area = &area
	} else if caller != nil && tasks.ScopeOf(*caller) == scope {
		in.Area = caller.TaskArea
	}
	task, err := t.deps.Tasks.Create(scope, in)
	if err != nil {
		t.log.Warn("create_task", "session", c.Session, "err", err)
		return nil, toolFailure("failed to create task")
	}
	var place []string
	if scope.Kind == koewire.TaskScopeProject {
		if p, ok := t.deps.Sessions.Project(scope.ID); ok {
			place = append(place, "project '"+p.Name+"'")
		}
	}
	if task.Area != nil {
		place = append(place, "area '"+*task.Area+"'")
	}
	suffix := ""
	if len(place) > 0 {
		suffix = " in " + strings.Join(place, ", ")
	}
	return Text("Task created" + suffix + ": " + title + " (id: " + task.ID + ")"), nil
}

// resolveTaskScope is the task list a call works on: the project's, named by
// query (UUID, exact name, then a name that contains it, case-insensitive) or
// else the caller's own list. caller is nil when the calling session is gone;
// failure is the error's text.
func (t *Tools) resolveTaskScope(sessionID, query string) (scope tasks.Scope, caller *koewire.Session, failure string) {
	if s, ok := t.deps.Sessions.Session(sessionID); ok {
		caller = &s
	}
	if query != "" {
		p, ok := findProject(t.deps.Sessions.Projects(), query)
		if !ok {
			return tasks.Scope{}, caller, "project not found: " + query
		}
		return tasks.ProjectScope(p.ID), caller, ""
	}
	if caller == nil {
		return tasks.Scope{}, nil, "session not found"
	}
	return tasks.ScopeOf(*caller), caller, ""
}

// findProject finds a project by UUID, exact name, then a name that contains
// it.
func findProject(projects []koewire.Project, query string) (koewire.Project, bool) {
	return findByRefOrPart(projects, query, idOfProject, nameOfProject)
}

// priorityArg reads a priority: "high" and "medium", anything else none.
func priorityArg(args Args) koewire.TaskPriority {
	switch args.str("priority") {
	case "high":
		return koewire.TaskPriorityHigh
	case "medium":
		return koewire.TaskPriorityMedium
	}
	return koewire.TaskPriorityNone
}
