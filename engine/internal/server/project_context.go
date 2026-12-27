// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A project's context: project.set_context on the core's projects
// (session.Manager.SetProjectContext).

// projectSetContext is project.set_context: a client's change is the
// user's.
func (d *Dispatcher) projectSetContext(_ rpc.Call, p *koewire.ProjectSetContextParams) (*koewire.ProjectSetContextResult, error) {
	proj, err := d.mgr.SetProjectContext(p.ProjectID, p.Context, session.ContextAuthorUser, "")
	switch {
	case errors.Is(err, session.ErrNotFound):
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	case err != nil:
		d.log.Error("cannot save the project context", "project", p.ProjectID, "err", err)
		return nil, err
	}
	return &koewire.ProjectSetContextResult{Project: proj}, nil
}
