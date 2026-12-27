// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"os"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/wire/koewire"
)

// Projects reads the engine's projects and sessions (the session.Manager).
type Projects interface {
	Project(id string) (koewire.Project, bool)
	Projects() []koewire.Project
	Sessions() []koewire.Session
}

// ProjectFolders are the folders of project id, the root first, as the
// app's MCPServersService.folders: the root folder (or, without one, the
// main session's folder) plus the folders of the project's agent sessions,
// whatever their agent (every one gets the project's servers), only those
// that exist and once each (symlinks resolved). ok is false when the
// project does not exist.
func ProjectFolders(projects Projects, id string) (folders []string, ok bool) {
	return projectFolders(projects, id, func(koewire.Session) bool { return true })
}

// ClaudeCodeFolders are ProjectFolders but only the root and the folders
// of the project's Claude Code sessions (a session that states no
// provider is one): where Claude Code reads its own settings.
func ClaudeCodeFolders(projects Projects, id string) (folders []string, ok bool) {
	return projectFolders(projects, id, func(s koewire.Session) bool {
		return s.Provider == nil || *s.Provider == koewire.AgentProviderClaudeCode
	})
}

// projectFolders are the root and the folders of project id's agent
// sessions that keep takes.
func projectFolders(projects Projects, id string, keep func(koewire.Session) bool) (folders []string, ok bool) {
	project, ok := projects.Project(id)
	if !ok {
		return nil, false
	}
	var sessions []koewire.Session
	for _, s := range projects.Sessions() {
		if s.ProjectID != nil && *s.ProjectID == project.ID && s.Kind == koewire.SessionKindAgent {
			sessions = append(sessions, s)
		}
	}
	var candidates []string
	if project.RootDirectory != nil && *project.RootDirectory != "" {
		candidates = append(candidates, *project.RootDirectory)
	} else if project.MainSessionID != nil {
		for _, s := range sessions {
			if s.ID == *project.MainSessionID {
				candidates = append(candidates, s.FullPath)
			}
		}
	}
	for _, s := range sessions {
		if keep(s) {
			candidates = append(candidates, s.FullPath)
		}
	}
	return uniqueFolders(candidates), true
}

// uniqueFolders keeps the folders that exist, once each by their resolved
// path: a session whose folder was deleted would make every CLI call fail.
func uniqueFolders(candidates []string) []string {
	folders := []string{}
	seen := map[string]bool{}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if fi, err := os.Stat(c); err != nil || !fi.IsDir() {
			continue
		}
		r := folderkey.Resolved(c)
		if seen[r] {
			continue
		}
		seen[r] = true
		folders = append(folders, c)
	}
	return folders
}
