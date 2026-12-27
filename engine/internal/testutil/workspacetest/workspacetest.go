// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package workspacetest is a fake workspace.Resolver for the tests of
// internal/domain/workspace and of the areas over it (git, files). It
// imports only the KoeWire types, so any of their tests can use it.
package workspacetest

import (
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// Resolver is a workspace.Resolver over fixed sessions and projects, keyed
// by their ids in lower case.
type Resolver struct {
	Sessions map[string]koewire.Session
	Projects map[string]koewire.Project
}

// Session is the session with id (any case).
func (f Resolver) Session(id string) (koewire.Session, bool) {
	s, ok := f.Sessions[strings.ToLower(id)]
	return s, ok
}

// Project is the project with id (any case).
func (f Resolver) Project(id string) (koewire.Project, bool) {
	p, ok := f.Projects[strings.ToLower(id)]
	return p, ok
}
