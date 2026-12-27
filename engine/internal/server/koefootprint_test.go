// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"io"
	"log/slog"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

type fakeFootprints struct {
	gave, took []string
	err        error
}

func (f *fakeFootprints) GiveToKoe(id string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.gave = append(f.gave, id)
	return true, nil
}

func (f *fakeFootprints) TakeFromKoe(id string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.took = append(f.took, id)
	return true, nil
}

func footprintRegistry(f *fakeFootprints, given *[]string) *rpc.Registry {
	reg := rpc.NewRegistry(slog.New(slog.NewTextHandler(io.Discard, nil)))
	RegisterKoeFootprint(reg, f, func(id string) bool { *given = append(*given, id); return true })
	return reg
}

const fpSession = "11111111-2222-4333-8444-555555555555"

// session.set_koe_footprint: a device, the Mac app and the desktop app
// give and take a session; a cli is refused, and the refusals of the
// session layer become typed errors. Giving tells Koe.
func TestSetKoeFootprintRoles(t *testing.T) {
	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleMacApp, rpc.RoleDesktopApp} {
		f := &fakeFootprints{}
		var given []string
		reg := footprintRegistry(f, &given)
		pr := rpctest.Principal(role)
		res := rpctest.Dispatch(t, reg, pr, koewire.RPCSessionSetKoeFootprint.NewCall("1", &koewire.SessionSetKoeFootprintParams{SessionID: fpSession, Koe: true}))
		if res.Error != nil || len(f.gave) != 1 || len(given) != 1 {
			t.Fatalf("%s give: %+v gave %v given %v", role, res.Error, f.gave, given)
		}
		res = rpctest.Dispatch(t, reg, pr, koewire.RPCSessionSetKoeFootprint.NewCall("2", &koewire.SessionSetKoeFootprintParams{SessionID: fpSession, Koe: false}))
		if res.Error != nil || len(f.took) != 1 || len(given) != 1 {
			t.Fatalf("%s take: %+v took %v given %v", role, res.Error, f.took, given)
		}
	}
	f := &fakeFootprints{}
	var given []string
	res := rpctest.Dispatch(t, footprintRegistry(f, &given), rpctest.Principal(rpc.RoleCLI),
		koewire.RPCSessionSetKoeFootprint.NewCall("1", &koewire.SessionSetKoeFootprintParams{SessionID: fpSession, Koe: true}))
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized || len(f.gave) != 0 || len(given) != 0 {
		t.Fatalf("cli: %+v gave %v", res.Error, f.gave)
	}
	for err, code := range map[error]koewire.RPCErrorCode{
		session.ErrNotFound:         koewire.RPCErrorCodeNotFound,
		session.ErrFootprintKoe:     koewire.RPCErrorCodeInvalidParams,
		session.ErrFootprintStopped: koewire.RPCErrorCodeInvalidParams,
	} {
		res := rpctest.Dispatch(t, footprintRegistry(&fakeFootprints{err: err}, &given), rpctest.Principal(rpc.RoleDevice),
			koewire.RPCSessionSetKoeFootprint.NewCall("1", &koewire.SessionSetKoeFootprintParams{SessionID: fpSession, Koe: true}))
		if res.Error == nil || res.Error.Code != code {
			t.Fatalf("%v: %+v", err, res.Error)
		}
	}
}
