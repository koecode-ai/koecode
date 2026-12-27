// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// projectUpdate is project.update (KoeWire): a project's name,
// colour and icon, and its agent and model (session.ChangeProjectAgent). A
// new name renames the main session too (renameProject); a new icon removes the
// picture (changeProjectIcon).
func (d *Dispatcher) projectUpdate(_ rpc.Call, p *koewire.ProjectUpdateParams) (*koewire.ProjectUpdateResult, error) {
	var name, color, icon string
	for _, f := range []struct {
		field string
		in    *string
		out   *string
	}{{"name", p.Name, &name}, {"color", p.Color, &color}, {"icon", p.Icon, &icon}} {
		if f.in == nil {
			continue
		}
		if *f.out = strings.TrimSpace(*f.in); *f.out == "" {
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%s: empty", f.field)
		}
	}
	before, ok := d.mgr.Project(p.ProjectID)
	if !ok {
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	}
	mainID := ""
	if p.MainSessionID != nil {
		// Another of the project's sessions becomes its
		// main one.
		s, ok := d.mgr.Session(*p.MainSessionID)
		if !ok {
			return nil, rpc.Errorf(koewire.RPCErrorCodeNotFound, "no session %s", *p.MainSessionID)
		}
		if s.ProjectID == nil || !strings.EqualFold(*s.ProjectID, before.ID) {
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, "session "+s.ID+" is not in project "+before.ID,
				texts.ProjectMainNotItsSession(s.Name, before.Name))
		}
		mainID = s.ID
	}
	setsAgent := p.Agent != nil || p.Model != nil
	var agent, model string
	var err error
	if setsAgent {
		if agent, model, err = d.mgr.ChangeProjectAgent(d.ctx, before, p.Agent, p.Model); err != nil {
			var ae *provider.AgentError
			if errors.As(err, &ae) {
				return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, ae.Err.Error(), ae.Text)
			}
			return nil, err
		}
	}
	err = d.mgr.UpdateProject(p.ProjectID, func(proj *koewire.Project) {
		if mainID != "" {
			proj.MainSessionID = &mainID
		}
		if name != "" {
			proj.Name = name
		}
		if color != "" {
			proj.Color = color
		}
		if setsAgent {
			proj.Agent, proj.Model = koewire.OptString(agent), koewire.OptString(model)
		}
		if icon != "" {
			proj.Icon, proj.CustomIcon, proj.Image = icon, nil, nil
		}
	})
	if errors.Is(err, session.ErrNotFound) {
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	}
	if errors.Is(err, session.ErrProjectName) {
		// Its main session could not take it: nothing changed.
		return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.ProjectNameNotAllowed())
	}
	if err != nil {
		d.log.Error("cannot save the project", "project", p.ProjectID, "err", err)
		return nil, err
	}
	if icon != "" && before.Image != nil {
		// The picture's file goes with it.
		if _, err := d.mgr.SetProjectImage(p.ProjectID, nil); err != nil {
			d.log.Warn("project.update: the old picture stays on disk", "project", p.ProjectID, "err", err)
		}
	}
	main := before.MainSessionID
	if mainID != "" {
		main = &mainID
	}
	if name != "" && main != nil {
		if err := d.mgr.RenameSession(*main, name); err != nil && !errors.Is(err, session.ErrNotFound) {
			d.log.Warn("project.update: main session not renamed", "project", p.ProjectID, "err", err)
		}
	}
	proj, ok := d.mgr.Project(p.ProjectID)
	if !ok {
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	}
	return &koewire.ProjectUpdateResult{Project: proj}, nil
}
