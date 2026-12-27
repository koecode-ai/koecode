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

// A project's picture (KoeWire): project.image and
// project.set_image on the core's projects (session.Manager.ProjectImage,
// SetProjectImage).

func (d *Dispatcher) projectImage(_ rpc.Call, p *koewire.ProjectImageParams) (*koewire.ProjectImageResult, error) {
	data, img, err := d.mgr.ProjectImage(p.ProjectID)
	switch {
	case errors.Is(err, session.ErrNotFound):
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	case errors.Is(err, session.ErrNoProjectImage):
		return nil, rpc.New(koewire.RPCErrorCodeNotFound, "project "+p.ProjectID+" has no picture")
	case err != nil:
		d.log.Error("cannot read the project's picture", "project", p.ProjectID, "err", err)
		return nil, err
	}
	return &koewire.ProjectImageResult{Image: img, Data: data}, nil
}

func (d *Dispatcher) projectSetImage(_ rpc.Call, p *koewire.ProjectSetImageParams) (*koewire.ProjectSetImageResult, error) {
	proj, err := d.mgr.SetProjectImage(p.ProjectID, p.Data)
	switch {
	case errors.Is(err, session.ErrNotFound):
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	case errors.Is(err, session.ErrNotImage):
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, err.Error())
	case err != nil:
		d.log.Error("cannot save the project's picture", "project", p.ProjectID, "err", err)
		return nil, err
	}
	return &koewire.ProjectSetImageResult{Project: proj}, nil
}
