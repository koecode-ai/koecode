// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/projecticons"
)

// Koe's organisation tools: list_projects, create_project, update_project,
// delete_project and update_session: only the string arguments that are
// present and not empty are read; a failure is «<tool> failed: <error>», a
// success the response as JSON. Lookups are strict (UUID or exact name,
// regardless of case), so a reorganisation never hits the wrong session or
// project.
//
// What the engine has no notion of is refused before anything changes, with
// the reason: a session's or a main session's folder moved with its
// conversation (`path`, a new `root` of a project with a main session), as
// the engine does not copy the CLI's conversations to a new folder. A
// project's picture (`image`) is a file on the engine's machine, as for the
// app.

// Organizer changes projects and sessions for the organisation tools
// (session.Manager), so clients see the change as any other.
type Organizer interface {
	// NewProject saves the project and its main session, stopped, or
	// nothing (session.Manager.NewProject).
	NewProject(ctx context.Context, req session.NewProjectRequest) (koewire.Project, session.Record, error)
	UpdateProject(id string, fn func(*koewire.Project)) error
	SetProjectContext(id, text, by, bySession string) (koewire.Project, error)
	// EditProjectContext changes parts of the context (textedit.Edit, in
	// order, all or nothing).
	EditProjectContext(id string, edits []textedit.Edit, by, bySession string) (koewire.Project, error)
	// SetProjectImage sets the project's picture from data (a PNG, JPEG or
	// GIF), or removes it when data is empty.
	SetProjectImage(id string, data []byte) (koewire.Project, error)
	DeleteProject(id string) error
	RenameSession(id, name string) error
	MoveSession(id, projectID string) error
}

// projectIcons are the icons a project may choose, in the apps' order, from
// their one source (assets/project-icons): the name the agent reads and the
// SF Symbol a project stores.
var projectIcons = projecticons.Icons()

// The engine's own refusals, worded for the agent.
const (
	pathNotAvailable = "moving a session to another folder (with its conversation) is not available in the KoeCode engine; create a new session in that folder instead"
	// imageInvalid: the picture could not be read.
	imageInvalid = "could not read the image at '%s' (a PNG, JPEG or GIF file)"
)

// maxImageFile is the largest picture file update_project reads.
const maxImageFile = 32 << 20

// readImageFile is the picture file at raw (~ expanded), or a failure for
// the agent.
func readImageFile(raw string) ([]byte, error) {
	path := expandedPath(raw)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxImageFile {
		return nil, toolFailure(fmt.Sprintf(imageInvalid, raw))
	}
	data, err := os.ReadFile(path) //nolint:gosec // the agent names the file, as with the app's update_project
	if err != nil {
		return nil, toolFailure(fmt.Sprintf(imageInvalid, raw))
	}
	return data, nil
}

// hasPicture tells whether a project shows a picture instead of its icon.
func hasPicture(p koewire.Project) bool { return p.Image != nil || p.CustomIcon != nil }

func (t *Tools) addOrganizationTools() {
	t.funcs["list_projects"] = t.orgTool("list_projects", nil, t.listProjects)
	t.funcs["create_project"] = t.orgTool("create_project", []string{"name", "root"}, t.createProject)
	t.funcs["update_project"] = t.orgEditTool("update_project", []string{"project"}, []string{"context"}, t.updateProject)
	t.funcs["delete_project"] = t.orgTool("delete_project", []string{"project"}, t.deleteProject)
	t.funcs["update_session"] = t.orgTool("update_session", []string{"session"}, t.updateSession)
	t.funcs["project_context"] = t.orgEditTool("project_context", nil, []string{"context"}, t.projectContext)
}

// orgArgs are the string arguments present and not empty, as the shim
// forwards them.
type orgArgs map[string]string

func (a orgArgs) has(key string) bool { _, ok := a[key]; return ok }

// orgTool is an organisation tool: fn gets the string arguments present
// and not empty, as the shim forwards them.
func (t *Tools) orgTool(name string, required []string, fn func(c Call, a orgArgs) (map[string]any, error)) toolFunc {
	return t.orgToolArgs(name, required, func(c Call, a orgArgs, _ Args) (map[string]any, error) { return fn(c, a) })
}

// orgEditTool is an organisation tool that also takes `edits` of its text
// fields (textEdits): fn gets them, nil when the call has none.
func (t *Tools) orgEditTool(name string, required []string, fields []string, fn func(c Call, a orgArgs, edits fieldEdits) (map[string]any, error)) toolFunc {
	return t.orgToolArgs(name, required, func(c Call, a orgArgs, args Args) (map[string]any, error) {
		edits, err := textEdits(args, fields...)
		if err != nil {
			return nil, err
		}
		return fn(c, a, edits)
	})
}

// orgToolArgs is orgTool with the call's own arguments too.
func (t *Tools) orgToolArgs(name string, required []string, fn func(c Call, a orgArgs, args Args) (map[string]any, error)) toolFunc {
	unavailable := unless("projects and sessions are not available", func() bool { return t.sessionsReady() && t.deps.Organizer != nil })
	return jsonTool(name, required, unavailable, func(c Call, args Args) (map[string]any, error) {
		a := orgArgs{}
		for k, v := range args {
			if s, ok := v.(string); ok && s != "" {
				a[k] = s
			}
		}
		return fn(c, a, args)
	})
}

// MARK: - list_projects

func (t *Tools) listProjects(_ Call, _ orgArgs) (map[string]any, error) {
	sessions := t.deps.Sessions.Sessions()
	projects := []map[string]any{}
	for _, p := range t.deps.Sessions.Projects() {
		count := 0
		for _, s := range sessions {
			if s.ProjectID != nil && strings.EqualFold(*s.ProjectID, p.ID) {
				count++
			}
		}
		d := map[string]any{
			"id":            p.ID,
			"name":          p.Name,
			"color":         p.Color,
			"icon":          iconName(p.Icon),
			"session_count": count,
		}
		if hasPicture(p) {
			d["has_custom_image"] = true
		}
		if p.RootDirectory != nil {
			d["root"] = *p.RootDirectory
		}
		if main, ok := t.mainSession(p); ok {
			d["main_session"] = map[string]any{"id": main.ID, "name": main.Name}
		}
		if p.Context != nil {
			d["context"] = *p.Context
		}
		projects = append(projects, d)
	}
	icons := make([]string, len(projectIcons))
	for i, ic := range projectIcons {
		icons[i] = ic.Name
	}
	return map[string]any{
		"projects":         projects,
		"available_colors": session.ProjectColors,
		"available_icons":  icons,
	}, nil
}

// iconName is the case name of a stored SF Symbol; one with no case is left
// as it is.
func iconName(symbol string) string {
	for _, ic := range projectIcons {
		if ic.Symbol == symbol {
			return ic.Name
		}
	}
	return symbol
}

// mainSession is the project's main session, when it has one that exists.
func (t *Tools) mainSession(p koewire.Project) (koewire.Session, bool) {
	if p.MainSessionID == nil {
		return koewire.Session{}, false
	}
	return t.deps.Sessions.Session(*p.MainSessionID)
}

// parsedOption is an optional argument as read: absent, a value, or invalid.
type parsedOption struct {
	present bool
	value   string
	invalid string
}

// parseColor reads a color name of the palette, any case.
func parseColor(a orgArgs) parsedOption {
	v := strings.ToLower(a["color"])
	if v == "" {
		return parsedOption{}
	}
	for _, c := range session.ProjectColors {
		if c == v {
			return parsedOption{present: true, value: c}
		}
	}
	return parsedOption{present: true, invalid: v}
}

// parseIcon reads a case name or its SF Symbol, any case; the value is the
// symbol a project stores.
func parseIcon(a orgArgs) parsedOption {
	v := strings.ToLower(a["icon"])
	if v == "" {
		return parsedOption{}
	}
	for _, ic := range projectIcons {
		if strings.ToLower(ic.Name) == v || ic.Symbol == v {
			return parsedOption{present: true, value: ic.Symbol}
		}
	}
	return parsedOption{present: true, invalid: v}
}

// expandedPath is raw with ~ expanded, the path made absolute and cleaned.
func expandedPath(raw string) string {
	p := platform.ExpandHome(raw)
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

// folderProblem is why path cannot be a project's folder: it must exist.
func folderProblem(path string) string {
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return "folder not found: " + path
	}
	return ""
}

// contextAuthor is who writes a project's context through a tool: Koe, or
// a session by its id.
func (t *Tools) contextAuthor(c Call) (by, bySession string) {
	if c.Role == catalog.RoleOrchestrator {
		return "orchestrator", ""
	}
	return "session", c.Session
}

// MARK: - create_project

func (t *Tools) createProject(c Call, a orgArgs) (map[string]any, error) {
	name := strings.TrimSpace(a["name"])
	if name == "" {
		return nil, toolFailure("missing project name")
	}
	if _, ok := t.findProjectStrict(name); ok {
		return nil, toolFailure(fmt.Sprintf("a project named '%s' already exists", name))
	}
	color := parseColor(a)
	if color.invalid != "" {
		return nil, toolFailure(fmt.Sprintf("unknown color '%s'; see list_projects", color.invalid))
	}
	icon := parseIcon(a)
	if icon.invalid != "" {
		return nil, toolFailure(fmt.Sprintf("unknown icon '%s'; see list_projects", icon.invalid))
	}
	var image []byte
	if raw, ok := a["image"]; ok && strings.ToLower(raw) != "none" {
		data, err := readImageFile(raw)
		if err != nil {
			return nil, err
		}
		image = data
	}
	rawRoot := strings.TrimSpace(a["root"])
	if rawRoot == "" {
		return nil, toolFailure("missing root: a project needs its root folder, where its main session lives")
	}
	root := expandedPath(rawRoot)
	if problem := folderProblem(root); problem != "" {
		return nil, toolFailure(problem)
	}
	p, main, err := t.deps.Organizer.NewProject(c.Ctx, session.NewProjectRequest{Name: name, Root: root, Color: color.value, Icon: icon.value})
	if errors.Is(err, session.ErrProjectName) {
		return nil, toolFailure(fmt.Sprintf("'%s' cannot be a project's name: %v", name, err))
	}
	if err != nil {
		return nil, err
	}
	res := map[string]any{"success": true, "id": p.ID, "name": p.Name, "root": root}
	if image != nil {
		if _, err := t.deps.Organizer.SetProjectImage(p.ID, image); err != nil {
			// The project exists: the picture is what failed, reported apart.
			res["image_set"] = false
		} else {
			res["image_set"] = true
		}
	}
	res["main_session"] = map[string]any{"id": main.ID(), "name": main.Session.Name}
	if text, ok := a["context"]; ok {
		by, bySession := t.contextAuthor(c)
		if _, err := t.deps.Organizer.SetProjectContext(p.ID, text, by, bySession); err != nil {
			t.log.Warn("create_project context", "project", p.ID, "err", err)
		}
	}
	return res, nil
}

// MARK: - update_project

func (t *Tools) updateProject(c Call, a orgArgs, edits fieldEdits) (map[string]any, error) {
	project, ok := t.findProjectStrict(a["project"])
	if !ok {
		return nil, toolFailure("project not found (use UUID or exact name from list_projects)")
	}
	color, icon := parseColor(a), parseIcon(a)
	if color.invalid != "" {
		return nil, toolFailure(fmt.Sprintf("unknown color '%s'; see list_projects", color.invalid))
	}
	if icon.invalid != "" {
		return nil, toolFailure(fmt.Sprintf("unknown icon '%s'; see list_projects", icon.invalid))
	}
	// Edits of the context that do not fit the text as it is now are
	// refused before anything changes; the store makes them again, under
	// its lock, on the text it holds then.
	contextEdits := edits["context"]
	if contextEdits != nil {
		if _, err := textedit.ApplyAll(contextText(project), contextEdits, 0); err != nil {
			return nil, err
		}
	}
	rawImage, hasImage := a["image"]
	clearImage := hasImage && strings.ToLower(rawImage) == "none"
	var image []byte
	if hasImage && !clearImage {
		data, err := readImageFile(rawImage)
		if err != nil {
			return nil, err
		}
		image = data
	}
	rawRoot, hasRoot := a["root"]
	var root *string
	if hasRoot && strings.ToLower(rawRoot) != "none" {
		r := expandedPath(rawRoot)
		if problem := folderProblem(r); problem != "" {
			return nil, toolFailure(problem)
		}
		root = &r
	}
	// Root first (the main session lives there): if it fails nothing else
	// changes. A root other than the main session's folder is refused: the
	// engine does not move its conversation.
	if hasRoot {
		if main, ok := t.mainSession(project); ok {
			if root == nil {
				return nil, toolFailure(fmt.Sprintf("project '%s' has a main session: its root folder can be changed but not removed", project.Name))
			}
			if filepath.Clean(main.FullPath) != *root {
				return nil, toolFailure(pathNotAvailable)
			}
		}
	}

	newName := strings.TrimSpace(a["name"])
	err := t.deps.Organizer.UpdateProject(project.ID, func(p *koewire.Project) {
		if hasRoot {
			p.RootDirectory = root
		}
		if newName != "" {
			p.Name = newName
		}
		if color.value != "" {
			p.Color = color.value
		}
		if icon.value != "" {
			// Changing the icon clears the custom picture.
			p.Icon, p.CustomIcon = icon.value, nil
		}
		if clearImage {
			p.CustomIcon = nil
		}
	})
	if errors.Is(err, session.ErrProjectName) {
		// Its main session carries the name: nothing changed.
		return nil, toolFailure(fmt.Sprintf("'%s' cannot be a project's name: %v", newName, err))
	}
	if err != nil {
		return nil, err
	}
	// After the icon, which clears the picture (changeProjectIcon).
	switch {
	case image != nil:
		if _, err := t.deps.Organizer.SetProjectImage(project.ID, image); err != nil {
			if errors.Is(err, session.ErrNotImage) {
				return nil, toolFailure(fmt.Sprintf(imageInvalid, rawImage))
			}
			return nil, err
		}
	case clearImage || icon.value != "":
		if _, err := t.deps.Organizer.SetProjectImage(project.ID, nil); err != nil {
			return nil, err
		}
	}
	// The main session carries the project's name (renameProject).
	if main, ok := t.mainSession(project); ok && newName != "" {
		if err := t.deps.Organizer.RenameSession(main.ID, newName); err != nil {
			t.log.Warn("update_project main session name", "project", project.ID, "err", err)
		}
	}
	if text, ok := a["context"]; ok {
		if strings.ToLower(text) == "none" {
			text = ""
		}
		by, bySession := t.contextAuthor(c)
		if _, err := t.deps.Organizer.SetProjectContext(project.ID, text, by, bySession); err != nil {
			return nil, err
		}
	} else if contextEdits != nil {
		by, bySession := t.contextAuthor(c)
		if _, err := t.deps.Organizer.EditProjectContext(project.ID, contextEdits, by, bySession); err != nil {
			return nil, err
		}
	}

	updated, ok := t.deps.Sessions.Project(project.ID)
	if !ok {
		return nil, toolFailure("project disappeared while updating")
	}
	res := map[string]any{
		"success":          true,
		"id":               updated.ID,
		"name":             updated.Name,
		"color":            updated.Color,
		"icon":             iconName(updated.Icon),
		"has_custom_image": hasPicture(updated),
		"has_context":      updated.Context != nil,
	}
	if updated.RootDirectory != nil {
		res["root"] = *updated.RootDirectory
	}
	return res, nil
}

// MARK: - delete_project

func (t *Tools) deleteProject(c Call, a orgArgs) (map[string]any, error) {
	project, ok := t.findProjectStrict(a["project"])
	if !ok {
		return nil, toolFailure("project not found (use UUID or exact name from list_projects)")
	}
	main, hasMain := t.mainSession(project)
	orphaned := 0
	for _, s := range t.deps.Sessions.Sessions() {
		if s.ProjectID != nil && strings.EqualFold(*s.ProjectID, project.ID) && !(hasMain && s.ID == main.ID) {
			orphaned++
		}
	}
	if err := t.deps.Organizer.DeleteProject(project.ID); err != nil {
		return nil, err
	}
	// The main session goes with the project; its conversation stays with the
	// agent, as any deleted session's.
	if hasMain && t.deps.Lifecycle != nil {
		if err := t.deps.Lifecycle.Delete(c.Ctx, main.ID); err != nil && !errors.Is(err, session.ErrNotFound) {
			return nil, err
		}
	}
	return map[string]any{"success": true, "name": project.Name, "sessions_left_without_project": orphaned}, nil
}

// MARK: - update_session

func (t *Tools) updateSession(_ Call, a orgArgs) (map[string]any, error) {
	s, ok := t.findSessionStrict(a["session"])
	if !ok {
		return nil, toolFailure("session not found (use UUID or exact name from list_sessions)")
	}
	projectQuery, hasProject := a["project"]
	if s.IsOrchestrator && hasProject {
		return nil, toolFailure("the orchestrator session cannot be assigned to a project")
	}
	if s.IsOrchestrator && strings.TrimSpace(a["name"]) != "" {
		return nil, toolFailure(session.ErrOrchestratorName.Error())
	}
	if owner, ok := t.isMain(s); ok {
		if hasProject {
			if p, found := t.findProjectStrict(projectQuery); !found || p.ID != owner.ID {
				return nil, toolFailure(fmt.Sprintf("'%s' is the main session of project '%s': it cannot leave it", s.Name, owner.Name))
			}
		}
		if a.has("path") {
			return nil, toolFailure(fmt.Sprintf("'%s' is the main session of project '%s': change the project's root with update_project instead", s.Name, owner.Name))
		}
	}

	// Resolved before anything changes, so an unknown project changes nothing.
	target, moving := "", false
	if hasProject {
		if strings.ToLower(projectQuery) != "none" {
			p, found := t.findProjectStrict(projectQuery)
			if !found {
				return nil, toolFailure(fmt.Sprintf("project not found: %s (create it with create_project first)", projectQuery))
			}
			target = p.ID
		}
		moving = true
	}
	// The folder would go first, and if it fails nothing else changes.
	if raw := strings.TrimSpace(a["path"]); raw != "" {
		if s.IsOrchestrator {
			return nil, toolFailure("the orchestrator's folder cannot be changed")
		}
		return nil, toolFailure(pathNotAvailable)
	}

	if moving {
		if _, isMain := t.isMain(s); !isMain {
			if err := t.deps.Organizer.MoveSession(s.ID, target); err != nil {
				return nil, err
			}
		}
	}
	if newName := strings.TrimSpace(a["name"]); newName != "" {
		// Renaming a main session renames its project (renameSession).
		if owner, isMain := t.isMain(s); isMain {
			if err := t.deps.Organizer.UpdateProject(owner.ID, func(p *koewire.Project) { p.Name = newName }); err != nil {
				return nil, err
			}
		}
		if err := t.deps.Organizer.RenameSession(s.ID, newName); err != nil {
			return nil, err
		}
	}

	updated, ok := t.deps.Sessions.Session(s.ID)
	if !ok {
		return nil, toolFailure("session disappeared while updating")
	}
	res := map[string]any{
		"success": true,
		"id":      updated.ID,
		"name":    updated.Name,
		"path":    updated.FullPath,
	}
	if updated.ProjectID != nil {
		if p, ok := t.deps.Sessions.Project(*updated.ProjectID); ok {
			res["project"] = p.Name
		}
	}
	return res, nil
}
