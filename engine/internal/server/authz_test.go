// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/domain/agentsettings"
	"koecode.ai/engine/internal/domain/alerts"
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/files"
	"koecode.ai/engine/internal/domain/foldertrust"
	"koecode.ai/engine/internal/domain/git"
	"koecode.ai/engine/internal/domain/mcpconfig"
	"koecode.ai/engine/internal/domain/plans"
	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// Every method the engine serves has a handler on the real registry (the
// Server's, the Dispatcher's and the domain areas' that serve.go
// registers), or is pending with the task that will implement it.
func TestRegistryCoverage(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	git.Register(f.srv.Registry(), git.Deps{Resolver: f.m})
	files.Register(f.srv.Registry(), files.Deps{Resolver: f.m})
	registerProcesses(t, f)
	if _, err := mcpconfig.Register(f.srv.Registry(), mcpconfig.Deps{Home: t.TempDir(), Dir: t.TempDir(), Projects: f.m}); err != nil {
		t.Fatal(err)
	}
	planSvc, err := plans.Register(f.srv.Registry(), plans.Deps{Dir: t.TempDir(), Projects: f.m})
	if err != nil {
		t.Fatal(err)
	}
	runs, err := plans.NewRunService(plans.RunConfig{Service: planSvc})
	if err != nil {
		t.Fatal(err)
	}
	runs.Register(f.srv.Registry())
	mcptools.Register(f.srv.Registry(), mcptools.Deps{})
	wake, err := autonomy.OpenStore(autonomy.StoreConfig{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	autonomy.RegisterDecisions(f.srv.Registry(), autonomy.DecisionRPCDeps{Service: autonomy.NewDecisionService(autonomy.DecisionDeps{Store: wake})})
	server.RegisterUpdateActions(f.srv.Registry(), nil)
	server.RegisterPower(f.srv.Registry(), nil)
	appimport.RegisterLegacyImport(f.srv.Registry(), nil)
	appimport.RegisterIdentity(f.srv.Registry(), &appimport.Identity{})
	server.RegisterShutdown(f.srv.Registry(), nil)
	server.RegisterKoeFootprint(f.srv.Registry(), f.m, nil)
	server.RegisterAgents(f.srv.Registry(), nil, server.AgentsOptions{})
	agentsettings.Register(f.srv.Registry(), nil, agentsettings.Events{})
	remote.RegisterUnavailable(f.srv.Registry())
	store, _, err := alerts.OpenStore(filepath.Join(t.TempDir(), alerts.FileName))
	if err != nil {
		t.Fatal(err)
	}
	alerts.Register(f.srv.Registry(), alerts.NewService(alerts.Deps{Store: store}))
	trust, err := foldertrust.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	foldertrust.Register(f.srv.Registry(), trust)
	if u := f.srv.Registry().Unhandled(); len(u) > 0 {
		t.Errorf("methods of the engine without a handler: %q", u)
	}
	// The engine's alerts are announced in welcome once registered.
}

// A paired device may not open pairing, list or revoke devices (x-auth,
// supuesto b); the local client may.
func TestDeviceMayNotAdministerPairing(t *testing.T) {
	f := newPairingFixture(t, nil)
	cert, deviceID := f.pairDevice(t, "iPhone de prueba")
	dev := f.expectAuthenticated(t, &cert, "iPhone de prueba")

	for _, tc := range []struct {
		method string
		params any
	}{
		{koewire.MethodPairingOpen, nil},
		{koewire.MethodPairingClose, nil},
		{koewire.MethodDeviceList, nil},
		{koewire.MethodDeviceRevoke, &koewire.DeviceRevokeParams{DeviceID: deviceID}},
	} {
		res := dev.Call(tc.method, tc.params)
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Errorf("%s from a device: %+v (error %+v), want unauthorized", tc.method, res, res.Error)
		}
	}
	if _, found := f.devices.Get(deviceID); !found {
		t.Fatal("the device revoked itself")
	}
	// What it may call still works.
	if res := dev.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Errorf("engine.ping from a device: %+v", res.Error)
	}

	// The local client lists and revokes.
	local := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	list, err := koewire.RPCDeviceList.ParseResult(local.Call(koewire.MethodDeviceList, nil))
	if err != nil || len(list.Devices) != 1 || list.Devices[0].DeviceID != deviceID || !list.Devices[0].Connected {
		t.Fatalf("device.list from the local client: %+v (%v)", list, err)
	}
	if res := local.Call(koewire.MethodDeviceRevoke, &koewire.DeviceRevokeParams{DeviceID: deviceID}); res.Error != nil {
		t.Fatalf("device.revoke from the local client: %+v", res.Error)
	}
	if _, found := f.devices.Get(deviceID); found {
		t.Fatal("device still trusted after device.revoke")
	}
}
