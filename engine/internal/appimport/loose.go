// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"context"
	"path/filepath"
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// legacyLooseKey is the in-progress key of the loose sessions' import.
const legacyLooseKey = "loose_sessions"

// ImportLooseSessions brings the sessions the app kept outside every project
// (App.Loose), which the engine keeps by project. Each one the engine lacks
// goes to the engine's project that holds its folder (projectHolding), and
// those no project holds make a new one per folder: its root is that folder
// and its main session, whose name it takes, the first agent session of them
// in the app's order (the first session when none is an agent). A session
// the engine has stays as it is, so repeating the import adds nothing. It
// touches no folder on disk. Their tasks follow them to the project.
//
// It runs after the app's projects are in the engine: the places are the
// engine's, whose projects have a root even when the app's had none.
func (li *Legacy) ImportLooseSessions(ctx context.Context) (*koewire.LegacyImportResult, error) {
	if err := li.sources(); err != nil {
		return nil, err
	}
	if !li.busy.take(legacyLooseKey) {
		return nil, rpc.New(koewire.RPCErrorCodeConflict, "another import of the loose sessions is in progress")
	}
	defer li.busy.release(legacyLooseKey)

	app, err := Load(ctx, li.Prefs)
	if err != nil {
		li.log().Warn("legacy.import: the app's preferences cannot be read", "err", err)
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the app's sessions cannot be read: %v", err)
	}
	res := &koewire.LegacyImportResult{Imported: koewire.LegacyImportCounts{Projects: new(int64(0)), Sessions: new(int64(0)), Tasks: new(int64(0))}}
	projects, sessions := li.Sessions.Projects(), li.Sessions.Sessions()

	var added []session.Record
	apart := map[string][]*Session{} // no project holds them, by folder
	records := map[*Session]session.Record{}
	var folders []string // of apart, in the app's order
	loose := app.Loose()
	for i, s := range loose {
		s.ProjectID = nil
		if have, ok := li.Sessions.Session(ids.Norm(s.ID)); ok {
			s.ProjectID = have.ProjectID
			continue
		}
		rec, err := appSessionRecord(*s, i)
		if err != nil {
			li.log().Warn("legacy.import: a loose session cannot be read", "session", s.ID, "err", err)
			res.Failed = append(res.Failed, koewire.LegacyImportFailure{Area: koewire.LegacyImportAreaSessions, Source: s.ID, Error: err.Error()})
			continue
		}
		rec.Session.TaskArea = new(rec.Session.Name) // as every imported session of a project
		dir := rec.Session.FullPath
		if id := projectHolding(dir, projects, sessions); id != "" {
			s.ProjectID = &id
			rec.Session.ProjectID = &id
			added = append(added, rec)
			continue
		}
		if apart[dir] == nil {
			folders = append(folders, dir)
		}
		apart[dir] = append(apart[dir], s)
		records[s] = rec
	}

	var made []koewire.Project
	for _, dir := range folders {
		id, main := ids.UUID(), max(0, slices.IndexFunc(apart[dir], func(s *Session) bool {
			return records[s].Session.Kind == koewire.SessionKindAgent
		}))
		for _, s := range apart[dir] {
			s.ProjectID = &id
			rec := records[s]
			rec.Session.ProjectID = &id
			added = append(added, rec)
		}
		first := records[apart[dir][main]]
		p := koewire.Project{
			ID: id, Name: first.Session.Name, RootDirectory: &dir, MainSessionID: new(ids.Norm(first.ID())),
			Color: session.NextProjectColor(projects), Icon: session.DefaultProjectIcon,
		}
		projects, made = append(projects, p), append(made, p)
	}
	// All at once: cut short between two, a repeat would find the first ones'
	// folders and place the rest inside them.
	if len(added) > 0 {
		if err := li.Sessions.AddImported(made, added); err != nil {
			return nil, err
		}
	}
	*res.Imported.Projects, *res.Imported.Sessions = int64(len(made)), int64(len(added))
	if err := li.importLooseTasks(app, loose, res); err != nil {
		return nil, err
	}
	li.log().Info("app loose sessions imported", "sessions", *res.Imported.Sessions, "projects", *res.Imported.Projects,
		"tasks", countOf(res.Imported.Tasks), "failed", len(res.Failed))
	return res, nil
}

// importLooseTasks gives the project of each loose session its tasks: those
// an earlier import left in the session's own list, where nobody in a
// project sees them, and those of its file not imported yet.
func (li *Legacy) importLooseTasks(app *App, loose []*Session, res *koewire.LegacyImportResult) error {
	if li.Tasks == nil {
		return nil
	}
	var total int64
	done := map[string]bool{}
	for _, s := range loose {
		if s.ProjectID == nil {
			continue
		}
		pid := ids.Norm(*s.ProjectID)
		moved, err := li.Tasks.MoveToProject(ids.Norm(s.ID), pid, s.taskArea())
		if err != nil {
			return err
		}
		total += int64(moved)
		if done[pid] {
			continue
		}
		done[pid] = true
		li.importTasks(app, &pid, res)
		total += countOf(res.Imported.Tasks)
	}
	res.Imported.Tasks = &total
	return nil
}

// projectHolding is the project with the folder nearest to dir, dir itself
// or one above it, among each project's root and its sessions' folders; ""
// when none holds it. At the same folder a root wins over a session's.
func projectHolding(dir string, projects []koewire.Project, sessions []koewire.Session) string {
	id, nearest := "", ""
	consider := func(project, folder string) {
		if folder = filepath.Clean(folder); len(folder) > len(nearest) && platform.Within(folder, dir) {
			id, nearest = project, folder
		}
	}
	for _, p := range projects {
		if p.RootDirectory != nil && *p.RootDirectory != "" {
			consider(p.ID, *p.RootDirectory)
		}
	}
	for _, s := range sessions {
		if s.ProjectID != nil && s.FullPath != "" {
			consider(*s.ProjectID, s.FullPath)
		}
	}
	return id
}
