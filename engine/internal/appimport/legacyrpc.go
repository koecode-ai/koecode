// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"context"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// LegacyImporter copies the Mac app's data into the engine on request
// (legacy.import): Legacy, on the app's sources the engine was configured
// with.
type LegacyImporter interface {
	// ImportProject replaces the engine's copy of the app's project with id
	// (lower case).
	ImportProject(ctx context.Context, projectID string) (*koewire.LegacyImportResult, error)
	// ImportGlobal replaces the engine's copy of the app's global layers.
	ImportGlobal(ctx context.Context) (*koewire.LegacyImportResult, error)
	// ImportProjectImages copies the app's pictures of the engine's
	// projects.
	ImportProjectImages(ctx context.Context) (*koewire.LegacyImportResult, error)
	// ImportLooseSessions brings the app's sessions of no project, each to a
	// project of the engine.
	ImportLooseSessions(ctx context.Context) (*koewire.LegacyImportResult, error)
}

// RegisterLegacyImport answers legacy.import with imp (x-auth: mac_app
// only); unavailable when imp is nil. It checks the parameters: exactly one
// of project_id (a UUID), global, project_images and loose_sessions true.
func RegisterLegacyImport(reg *rpc.Registry, imp LegacyImporter) {
	rpc.Handle(reg, koewire.RPCLegacyImport, func(c rpc.Call, p *koewire.LegacyImportParams) (*koewire.LegacyImportResult, error) {
		global := p.Global != nil && *p.Global
		pictures := p.ProjectImages != nil && *p.ProjectImages
		loose := p.LooseSessions != nil && *p.LooseSessions
		modes := 0
		for _, on := range []bool{p.ProjectID != nil, global, pictures, loose} {
			if on {
				modes++
			}
		}
		switch {
		case modes != 1:
			return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "legacy.import takes one of project_id, global, project_images and loose_sessions")
		case p.ProjectID != nil && !ids.IsUUID(strings.TrimSpace(*p.ProjectID)):
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "project_id %q is not a UUID", *p.ProjectID)
		case imp == nil:
			return nil, rpc.New(koewire.RPCErrorCodeUnavailable, "this engine imports nothing from the app")
		case global:
			return imp.ImportGlobal(c.Ctx)
		case pictures:
			return imp.ImportProjectImages(c.Ctx)
		case loose:
			return imp.ImportLooseSessions(c.Ctx)
		}
		return imp.ImportProject(c.Ctx, ids.Norm(*p.ProjectID))
	})
}
