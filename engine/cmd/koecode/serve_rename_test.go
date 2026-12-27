// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// renameEngine calls engine.rename on a client of its own.
func (r *serveRun) renameEngine(t *testing.T, name string) koewire.EngineInfo {
	t.Helper()
	c := r.dialKoeWire(t)
	res, err := koewire.RPCEngineRename.ParseResult(c.Call(koewire.MethodEngineRename, &koewire.EngineRenameParams{Name: &name}))
	if err != nil {
		t.Fatalf("engine.rename %q: %v", name, err)
	}
	return res.Engine
}

// The name a client set survives a restart and wins over `serve --name`:
// it is in welcome, engine.info and the pairing links of the new run, and
// an empty name goes back to --name's, also after a restart.
func TestServeEngineRenamePersists(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeFlags(t, data, cwd, script.Script{}, nil, []string{serveTCP})
	if got := r.renameEngine(t, "Estudio"); got.EngineName != "Estudio" {
		t.Fatalf("rename: %+v", got)
	}
	id := r.engine.id.EngineID()
	r.stopServe(t)

	r = startServeFlags(t, data, cwd, script.Script{}, nil, []string{serveTCP})
	c := r.dialKoeWire(t)
	if c.Welcome.Engine.EngineName != "Estudio" || c.Welcome.Engine.EngineID != id {
		t.Fatalf("welcome after restart: %+v, want Estudio (it wins over --name)", c.Welcome.Engine)
	}
	info, err := koewire.RPCEngineInfo.ParseResult(c.Call(koewire.MethodEngineInfo, nil))
	if err != nil || info.Engine.EngineName != "Estudio" {
		t.Fatalf("engine.info after restart: %+v, %v", info, err)
	}
	win, err := koewire.RPCPairingOpen.ParseResult(c.Call(koewire.MethodPairingOpen, nil))
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairlink.ParseLink(win.Link)
	if err != nil || link.Name != "Estudio" {
		t.Fatalf("pairing link after restart: %+v, %v", link, err)
	}

	if got := r.renameEngine(t, ""); got.EngineName != "motor-de-prueba" {
		t.Fatalf("reset: %+v, want --name's", got)
	}
	r.stopServe(t)
	r = startServeFlags(t, data, cwd, script.Script{}, nil, []string{serveTCP})
	if c := r.dialKoeWire(t); c.Welcome.Engine.EngineName != "motor-de-prueba" {
		t.Fatalf("welcome after the reset and a restart: %+v", c.Welcome.Engine)
	}
}
