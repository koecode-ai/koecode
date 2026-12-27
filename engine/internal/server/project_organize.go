// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"strings"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// projectDelete is project.delete (KoeWire): the project goes,
// its sessions stay without one (its main session too) and nothing on disk
// is touched. The processes service forgets the project's processes on
// project.removed. Refused while one of its sessions is busy, as
// stop_session refuses one.
func (d *Dispatcher) projectDelete(_ rpc.Call, p *koewire.ProjectDeleteParams) (*koewire.ProjectDeleteResult, error) {
	proj, ok := d.mgr.Project(p.ProjectID)
	if !ok {
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	}
	for _, s := range d.mgr.Sessions() {
		if s.ProjectID == nil || !strings.EqualFold(*s.ProjectID, proj.ID) || s.Status != koewire.SessionStatusRunning {
			continue
		}
		if reason := session.BusyReason(s); reason != "" {
			return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "session "+s.ID+" is "+reason,
				texts.ProjectBusy(proj.Name, s.Name))
		}
	}
	err := d.mgr.DeleteProject(proj.ID)
	if errors.Is(err, session.ErrNotFound) {
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	}
	if err != nil {
		d.log.Error("cannot delete the project", "project", proj.ID, "err", err)
		return nil, err
	}
	d.log.Info("project deleted", "project", proj.ID)
	return &koewire.ProjectDeleteResult{}, nil
}

// projectReorder is project.reorder (KoeWire): the whole list
// of projects in a new order.
func (d *Dispatcher) projectReorder(_ rpc.Call, p *koewire.ProjectReorderParams) (*koewire.ProjectReorderResult, error) {
	projects, err := d.mgr.ReorderProjects(p.ProjectIDs)
	if errors.Is(err, session.ErrProjectOrder) {
		n := len(d.mgr.Projects())
		return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, "project_ids must name each project once",
			texts.ProjectOrderMismatch(n))
	}
	if err != nil {
		d.log.Error("cannot save the projects' order", "err", err)
		return nil, err
	}
	return &koewire.ProjectReorderResult{Projects: projects}, nil
}
