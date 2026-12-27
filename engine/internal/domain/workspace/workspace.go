// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package workspace is what the git and files areas share: the scope a
// call names (exactly one of session_id and project_id) and the folder it
// stands for, the topic its events go out on, the folders a listing and
// the watcher skip, and the natural order of names. It is not an area: it
// has no methods, no store and no events, and the areas import it (they do
// not import each other).
package workspace

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Resolver finds the sessions and projects a scope names. The core
// (session.Manager) implements it, and the assembly hands it to the areas.
// A stopped session is still found: only a session that is not registered
// is unknown.
type Resolver interface {
	// Session is the registered session with id (any case).
	Session(id string) (koewire.Session, bool)
	// Project is the project with id (any case).
	Project(id string) (koewire.Project, bool)
}

// The errors of Resolve, for errors.Is. Each answers with its rpc code (registered in init).
var (
	// ErrScope: none, or both, of session_id and project_id
	// (invalid_params).
	ErrScope = errors.New("exactly one of session_id and project_id is required")
	// ErrUnknownSession: no session has the id (not_found).
	ErrUnknownSession = errors.New("unknown session")
	// ErrUnknownProject: no project has the id (not_found).
	ErrUnknownProject = errors.New("unknown project")
	// ErrNoRoot: the project has no root_directory, or the session no
	// folder (invalid_params).
	ErrNoRoot = errors.New("the scope has no folder")
)

func init() {
	rpc.RegisterCode(ErrScope, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrUnknownSession, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(ErrUnknownProject, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(ErrNoRoot, koewire.RPCErrorCodeInvalidParams)
}

// Scope is what a call's session_id or project_id stands for.
type Scope struct {
	// SessionID is the session the call named (lower case), empty when it
	// named a project.
	SessionID string
	// ProjectID is the project the call named, or the session's project
	// (lower case); empty for a session without a project.
	ProjectID string
	// Root is the folder (the session's full_path, the project's
	// root_directory), cleaned, as the core holds it (not resolved through
	// symlinks: answers use this form, the one the client knows).
	Root string
	// Topic is the topic the scope's events go out on: the project's when
	// there is one (a project, or a session of a project), else the
	// session's.
	Topic session.Topic
}

// Resolve is the scope of a call: exactly one of sessionID and projectID
// (nil or empty is absent). Errors are ErrScope, ErrUnknownSession,
// ErrUnknownProject and ErrNoRoot (wrapped, with the id).
func Resolve(r Resolver, sessionID, projectID *string) (Scope, error) {
	sid, pid := text(sessionID), text(projectID)
	switch {
	case (sid == "") == (pid == ""):
		return Scope{}, ErrScope
	case sid != "":
		s, ok := r.Session(sid)
		if !ok {
			return Scope{}, fmt.Errorf("%w: %s", ErrUnknownSession, sid)
		}
		sc := Scope{SessionID: lower(s.ID), Topic: session.SessionTopic(lower(s.ID))}
		if s.ProjectID != nil && *s.ProjectID != "" {
			sc.ProjectID = lower(*s.ProjectID)
			sc.Topic = session.ProjectTopic(sc.ProjectID)
		}
		root, ok := folder(s.FullPath)
		if !ok {
			return Scope{}, fmt.Errorf("%w: session %s", ErrNoRoot, sid)
		}
		sc.Root = root
		return sc, nil
	default:
		p, ok := r.Project(pid)
		if !ok {
			return Scope{}, fmt.Errorf("%w: %s", ErrUnknownProject, pid)
		}
		var dir string
		if p.RootDirectory != nil {
			dir = *p.RootDirectory
		}
		root, ok := folder(dir)
		if !ok {
			return Scope{}, fmt.Errorf("%w: project %s has no root_directory", ErrNoRoot, pid)
		}
		id := lower(p.ID)
		return Scope{ProjectID: id, Root: root, Topic: session.ProjectTopic(id)}, nil
	}
}

// folder is dir cleaned; ok is false when it is empty or not absolute.
func folder(dir string) (string, bool) {
	if strings.TrimSpace(dir) == "" || !filepath.IsAbs(dir) {
		return "", false
	}
	return filepath.Clean(dir), true
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

func lower(id string) string { return strings.ToLower(id) }
