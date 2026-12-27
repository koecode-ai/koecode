// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const rpcSchemaDir = "../../../../protocol/schema/koewire/rpc"

// TestMethodsMatchSchema: Methods says what each rpc/<method>.json says,
// read here without koegen, with its defaults (callee engine, ordered).
func TestMethodsMatchSchema(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(rpcSchemaDir, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no rpc schemas: %v", err)
	}
	if len(Methods) != len(paths) || len(RPCMethods) != len(paths) {
		t.Fatalf("Methods has %d entries and RPCMethods %d, the schema %d methods", len(Methods), len(RPCMethods), len(paths))
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Title       string   `json:"title"`
			Auth        []string `json:"x-auth"`
			Callee      string   `json:"x-callee"`
			Concurrency string   `json:"x-concurrency"`
			Capability  string   `json:"x-capability"`
		}
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if doc.Callee == "" {
			doc.Callee = "engine"
		}
		if doc.Concurrency == "" {
			doc.Concurrency = "ordered"
		}
		info, ok := Methods[doc.Title]
		if !ok {
			t.Errorf("%s: not in Methods", doc.Title)
			continue
		}
		var auth []string
		for _, r := range info.Auth {
			auth = append(auth, string(r))
		}
		if info.Name != doc.Title || !slices.Equal(auth, doc.Auth) || string(info.Callee) != doc.Callee ||
			string(info.Concurrency) != doc.Concurrency || string(info.Capability) != doc.Capability {
			t.Errorf("%s: Methods has %+v, the schema says %+v", doc.Title, info, doc)
		}
	}
}

// TestMethodRoles: the roles of every method, as ../protocol/schema/koewire/README.md «Who
// may call a method» gives them: only the user's local clients (the Mac app,
// the desktop app and the CLI) manage devices.
func TestMethodRoles(t *testing.T) {
	// The user's clients: a paired device, the local CLI and the two
	// desktop apps (the Mac app, and the desktop app on Linux). desktop_app may call all that cli may, plus
	// engine.shutdown, koe.update_agent and session.set_koe_footprint.
	clients := []Role{RoleDevice, RoleCLI, RoleDesktopApp, RoleMacApp}
	local := []Role{RoleCLI, RoleDesktopApp, RoleMacApp}
	want := map[string][]Role{
		MethodEnginePing:           append([]Role{RoleUnauthenticated}, clients...),
		MethodPairingClaim:         append([]Role{RoleUnauthenticated}, clients...),
		MethodPairingPinExchange:   append([]Role{RoleUnauthenticated}, clients...),
		MethodPairingPinConfirm:    append([]Role{RoleUnauthenticated}, clients...),
		MethodPairingOpen:          local,
		MethodPairingClose:         local,
		MethodDeviceList:           local,
		MethodDeviceRevoke:         local,
		MethodDeviceUnpair:         {RoleDevice},
		MethodDeviceRegisterPush:   {RoleDevice},
		MethodDeviceUnregisterPush: {RoleDevice},
		// The alerts through the push relay: only the local CLI (and the
		// desktop app, which may call all a cli may) reads and tests them.
		MethodAlertStatus: {RoleCLI, RoleDesktopApp},
		MethodAlertTest:   {RoleCLI, RoleDesktopApp},
		// The engine's updates: every client of the
		// user's, never a session's process.
		MethodEngineUpdateStatus:    clients,
		MethodEngineUpdateApply:     clients,
		MethodEngineRestartWhenIdle: clients,
		// The MCP configuration: a device reads it, with the values masked,
		// and edits user servers or switches a project server.
		MethodMcpConfigSetUserEnabled: clients,
		MethodMcpConfigSetEnabled:     clients,
		MethodMcpConfigCustomize:      local,
		MethodMcpConfigSave:           clients,
		MethodMcpConfigSaveToProject:  local,
		MethodMcpConfigRevert:         local,
		MethodMcpConfigRemove:         clients,
		MethodMcpConfigSetToolDenied:  local,
		// koecode mcp: only a session's process.
		MethodMcpCall: {RoleSession},
		// The Mac app's own engine:
		// importing its data and identity are the Mac app's alone.
		MethodLegacyImport:   {RoleMacApp},
		MethodIdentityImport: {RoleMacApp},
		// The agent settings an older Mac app kept.
		MethodAgentsImportSettings: {RoleMacApp},
		// «Quit and stop sessions» is also the Linux desktop app's.
		MethodEngineShutdown: {RoleDesktopApp, RoleMacApp},
		// The hand-over to the engine: the app reads its
		// engine's TCP port.
		MethodEngineTcpStatus: {RoleMacApp},
		// Koe's agent: only the user's own clients change it; a script
		// (cli) only reads it.
		MethodKoeUpdateAgent: {RoleDevice, RoleDesktopApp, RoleMacApp},
		// Giving a session to Koe or taking it: the user's own clients,
		// never a script (cli).
		MethodSessionSetKoeFootprint: {RoleDevice, RoleDesktopApp, RoleMacApp},
		// The user's switches of alerts: only the user's own clients
		// change them; a script (cli) only reads them.
		MethodAlertUpdateSettings: {RoleDevice, RoleDesktopApp, RoleMacApp},
		// Remote access: remote.status, remote.set and remote.rotate are
		// every client's (the default); a device registers its own node
		// key; the local forwards only make sense on the engine's machine.
		MethodRemoteTailcat:      {RoleDevice},
		MethodRemoteForward:      local,
		MethodRemoteForwardClose: local,
		MethodRemoteForwardRoute: local,
		MethodRemoteForwardKey:   local,
		// Folder trust: the apps of the engine's computer ask the user
		// when they create or open a project; a device does not, and an
		// agent never answers it for the user.
		MethodFolderTrustStatus: local,
		MethodFolderTrustSet:    local,
		// The ports a loopback tunnel may reach: only a device opens
		// tunnels (a local client reaches the loopback itself).
		MethodLoopbackPorts: {RoleDevice},
	}
	for name, info := range Methods {
		w, ok := want[name]
		if !ok {
			w = clients
		}
		got := slices.Clone(info.Auth)
		slices.Sort(got)
		w = slices.Clone(w)
		slices.Sort(w)
		if !slices.Equal(got, w) {
			t.Errorf("%s: roles %v, want %v", name, info.Auth, w)
		}
		// desktop_app = cli + engine.shutdown + koe.update_agent +
		// session.set_koe_footprint + alert.update_settings: nothing else
		// tells them apart.
		extra := name == MethodEngineShutdown || name == MethodKoeUpdateAgent || name == MethodSessionSetKoeFootprint || name == MethodAlertUpdateSettings
		if desk, cli := info.Allows(RoleDesktopApp), info.Allows(RoleCLI); desk != (cli || extra) || (extra && cli) {
			t.Errorf("%s: desktop_app %v, cli %v", name, desk, cli)
		}
		// A session's process (koecode mcp) calls no client method: only
		// the mcp.* methods, and nobody else calls those.
		if mcp := strings.HasPrefix(name, "mcp."); info.Allows(RoleSession) != mcp {
			t.Errorf("%s: allows the session role: %v", name, info.Allows(RoleSession))
		}
	}
}

// TestToMap: ToMap encodes a generated struct as the descriptors do, and
// refuses anything else.
func TestToMap(t *testing.T) {
	res := EnginePingResult{Ts: 42}
	m, ok := ToMap(&res)
	if !ok || m["ts"] != int64(42) {
		t.Fatalf("ToMap = %v, %v", m, ok)
	}
	if want := RPCEnginePing.NewResult("1", &res).Result; want["ts"] != m["ts"] || len(want) != len(m) {
		t.Errorf("ToMap = %v, RPCEnginePing.NewResult has %v", m, want)
	}
	if _, ok := ToMap(map[string]any{}); ok {
		t.Error("ToMap accepted a map")
	}
	if _, ok := ToMap(nil); ok {
		t.Error("ToMap accepted nil")
	}
}
