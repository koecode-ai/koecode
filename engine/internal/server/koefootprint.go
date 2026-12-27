// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// KoeFootprints is what session.set_koe_footprint needs: the session
// layer's footprint (session.Manager).
type KoeFootprints interface {
	GiveToKoe(id string) (bool, error)
	TakeFromKoe(id string) (bool, error)
}

// RegisterKoeFootprint answers session.set_koe_footprint on reg (the
// registry checks the role: a cli or a session may not set the footprint).
// given, when not nil, tells Koe that the user gave it session id (autonomy
// Service.SessionGiven).
func RegisterKoeFootprint(reg *rpc.Registry, k KoeFootprints, given func(id string) bool) {
	rpc.Handle(reg, koewire.RPCSessionSetKoeFootprint, func(_ rpc.Call, p *koewire.SessionSetKoeFootprintParams) (*koewire.SessionSetKoeFootprintResult, error) {
		var err error
		if p.Koe {
			var changed bool
			if changed, err = k.GiveToKoe(p.SessionID); err == nil && changed && given != nil {
				given(p.SessionID)
			}
		} else {
			_, err = k.TakeFromKoe(p.SessionID)
		}
		switch {
		case err == nil:
			return &koewire.SessionSetKoeFootprintResult{}, nil
		case errors.Is(err, session.ErrNotFound):
			return nil, rpc.Errorf(koewire.RPCErrorCodeNotFound, "no session %s", p.SessionID)
		case errors.Is(err, session.ErrFootprintKoe), errors.Is(err, session.ErrFootprintStopped):
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%v", err)
		}
		return nil, err
	})
}
