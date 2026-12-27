// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package internal_test checks the engine's dependency rules: which of
// its packages may import which.
package internal_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/gosrc"
)

const (
	// wirePkg is the protocol's generated types and codec (KoeWire).
	wirePkg    = gosrc.Module + "/internal/wire/koewire"
	moduleRoot = ".."
)

// core are the packages below the protocol: they never import the
// transport or the server.
var core = []string{
	gosrc.Module + "/internal/session",
	gosrc.Module + "/internal/provider",
	gosrc.Module + "/internal/host",
	gosrc.Module + "/internal/domain",
}

var protocol = []string{
	gosrc.Module + "/internal/transport",
	gosrc.Module + "/internal/server",
}

// sessionPkg is the session core. Its KoeWire methods are served by
// internal/server, so it does not import the RPC registry either; its
// external tests may import the server to serve them.
const sessionPkg = gosrc.Module + "/internal/session"

// rpcPkg is the RPC registry the server answers KoeWire calls with.
const rpcPkg = gosrc.Module + "/internal/rpc"

const domainPkg = gosrc.Module + "/internal/domain"

// workspacePkg is what the git and files areas share: it is under
// internal/domain but is not an area, so any area may import it; it
// imports no area.
const workspacePkg = domainPkg + "/workspace"

// gitexecPkg runs git for the git area and the plans: it is not an area,
// so it imports none of internal/domain.
const gitexecPkg = gosrc.Module + "/internal/gitexec"

// fswatchPkg is the generic file watcher: it imports nothing of the
// engine.
const fswatchPkg = gosrc.Module + "/internal/fswatch"

// seen are packages the rules must have checked once they exist, so a
// rule cannot pass because the walk missed them.
var seen = []string{
	workspacePkg,
	domainPkg + "/git",
	domainPkg + "/files",
	domainPkg + "/processes",
	domainPkg + "/mcpconfig",
	fswatchPkg,
	appimportPkg,
	gitexecPkg,
}

// transportPkg is the connections without a protocol: it imports no
// protocol package.
const transportPkg = gosrc.Module + "/internal/transport"

// protocolPkgs are the packages internal/transport may not import.
var protocolPkgs = []string{
	wirePkg,
	gosrc.Module + "/internal/server",
	gosrc.Module + "/internal/session",
}

// tailcatPkgs are Tailcat and the Tailscale code under it: only
// internal/tailcatnet, the remote access service and cmd/koecode wire them;
// the transport, the server and the core know the tunnel only through
// small functions (a listener, a node key as text).
var tailcatPkgs = []string{
	"tailscale.com",
	"github.com/tailscale/tailcat",
}

func under(pkg string, bases []string) bool {
	for _, b := range bases {
		if gosrc.Under(pkg, b) {
			return true
		}
	}
	return false
}

// TestDependencyRules:
//   - session, provider, host and domain import neither transport nor
//     server, also in their own (internal) tests;
//   - internal/session does not import internal/rpc either: its methods
//     are registered by the server;
//   - internal/fswatch imports nothing of the engine;
//   - internal/gitexec imports no package of internal/domain, also in its
//     tests;
//   - internal/transport imports no protocol package (internal/wire/koewire,
//     internal/server) nor the core, also in its tests;
//   - internal/transport, internal/server and the core import neither
//     Tailcat nor tailscale.com, also in their tests.
func TestDependencyRules(t *testing.T) {
	checked := map[string]int{}
	gosrc.Walk(t, moduleRoot, 100, nil, func(f gosrc.File) {
		external := f.Test && strings.HasSuffix(f.AST.Name.Name, "_test")
		for _, p := range gosrc.Imports(f) {
			if under(f.Pkg, core) && !external && under(p, protocol) {
				t.Errorf("%s imports %s: the core does not depend on the protocol", f.Rel, p)
			}
			if gosrc.Under(f.Pkg, sessionPkg) && !external && gosrc.Under(p, rpcPkg) {
				t.Errorf("%s imports %s: the session's methods are registered by the server", f.Rel, p)
			}
			if (under(f.Pkg, protocol) || under(f.Pkg, core)) && under(p, tailcatPkgs) {
				t.Errorf("%s imports %s: only the remote access service knows Tailcat", f.Rel, p)
			}
			if f.Pkg == transportPkg && under(p, protocolPkgs) {
				t.Errorf("%s imports %s: internal/transport knows no protocol", f.Rel, p)
			}
			if gosrc.Under(f.Pkg, gitexecPkg) && gosrc.Under(p, domainPkg) {
				t.Errorf("%s imports %s: internal/gitexec imports no domain package", f.Rel, p)
			}
			if gosrc.Under(f.Pkg, fswatchPkg) && !external && gosrc.Under(p, gosrc.Module) && !gosrc.Under(p, fswatchPkg) {
				t.Errorf("%s imports %s: internal/fswatch imports nothing of the engine", f.Rel, p)
			}
		}
		for _, c := range seen {
			if gosrc.Under(f.Pkg, c) {
				checked[c]++
			}
		}
		for _, c := range core {
			if gosrc.Under(f.Pkg, c) {
				checked[c]++
			}
		}
		if f.Pkg == transportPkg {
			checked[transportPkg]++
		}
	})
	// The rules are only worth something if they saw the core and the
	// transport.
	for _, c := range append(core[:3:3], transportPkg) {
		if checked[c] == 0 {
			t.Errorf("no file of %s checked", c)
		}
	}
	for _, c := range seen {
		dir := filepath.Join(moduleRoot, strings.TrimPrefix(c, gosrc.Module+"/"))
		if _, err := os.Stat(dir); err == nil && checked[c] == 0 {
			t.Errorf("no file of %s checked", c)
		}
	}
}

// domainForbidden are the packages no file of internal/domain imports,
// tests included: the server and the transport. internal/wire/koewire (the
// generated KoeWire types) is the domain's vocabulary and stays free.
var domainForbidden = []string{
	gosrc.Module + "/internal/server",
	gosrc.Module + "/internal/transport",
}

// domainAreas are the domain packages this rule must have seen (workspace
// is not an area, but the rule checks it too: it imports none).
var domainAreas = []string{"alerts", "tasks", "knowledge", "git", "files", "processes", "mcpconfig", "workspace", "plans", "autonomy", "voicevocab"}

// TestDomainImports: no file of a domain package (internal/domain/*), its
// tests included, imports internal/server, or internal/transport, nor a
// package of another domain area (what they share goes through
// internal/session or small interfaces of the user's own). A domain
// area's own external test package may import the area.
// internal/domain/workspace, shared by git and files, is not an area: any
// may import it, and it imports none.
func TestDomainImports(t *testing.T) {
	seen := map[string]int{}
	gosrc.Walk(t, moduleRoot, 100, nil, func(f gosrc.File) {
		if !gosrc.Under(f.Pkg, domainPkg) {
			return
		}
		area := domainOf(f.Pkg)
		seen[area]++
		for _, p := range gosrc.Imports(f) {
			if under(p, domainForbidden) {
				t.Errorf("%s imports %s: a domain package knows neither the server nor the transport", f.Rel, p)
			}
			if gosrc.Under(p, domainPkg) && domainOf(p) != area && !gosrc.Under(p, workspacePkg) {
				t.Errorf("%s imports %s: domain packages do not import each other", f.Rel, p)
			}
		}
	})
	for _, a := range domainAreas {
		if seen[a] == 0 {
			t.Errorf("no file of %s/%s checked", domainPkg, a)
		}
	}
}

// domainOf is the area of a package under internal/domain
// (internal/domain/tasks/store → tasks).
func domainOf(pkg string) string {
	rest := strings.TrimPrefix(pkg, domainPkg+"/")
	area, _, _ := strings.Cut(rest, "/")
	return area
}

// devicesPkg makes the device rpcs: it knows the connections only through
// what the server exposes, so it imports neither the server nor the
// transport, also in its tests.
const devicesPkg = gosrc.Module + "/internal/devices"

func TestDevicesImports(t *testing.T) {
	checkNoServer(t, devicesPkg)
}

// mcpPkg is the koecode MCP server and its tools: they reach the engine as
// a KoeWire client, so they import neither the server nor the transport, also in
// their tests.
const mcpPkg = gosrc.Module + "/internal/mcp"

func TestMCPImports(t *testing.T) {
	checkNoServer(t, mcpPkg)
}

// checkNoServer fails if a file under base, tests included, imports
// internal/server or internal/transport; internal/wire/koewire is free.
func checkNoServer(t *testing.T, base string) {
	t.Helper()
	forbidden := []string{gosrc.Module + "/internal/server", transportPkg}
	name := strings.TrimPrefix(base, gosrc.Module+"/")
	seen := 0
	gosrc.Walk(t, moduleRoot, 100, nil, func(f gosrc.File) {
		if !gosrc.Under(f.Pkg, base) {
			return
		}
		seen++
		for _, p := range gosrc.Imports(f) {
			if under(p, forbidden) {
				t.Errorf("%s imports %s: %s knows neither the server nor the transport", f.Rel, p, name)
			}
		}
	})
	if seen == 0 {
		t.Errorf("no file of %s checked", base)
	}
}

// appimportPkg is the hand-over from the Mac app (its preferences, data
// folder and identity): only the engine's wiring (cmd/koecode), the
// fixture of the app's data and tests import it, so it can be taken out
// whole. It may import the areas and the server; none of them imports it.
const appimportPkg = gosrc.Module + "/internal/appimport"

// appimportUsers are the packages, besides appimport itself, whose
// shipped files may import it.
var appimportUsers = []string{
	gosrc.Module + "/cmd/koecode",
	gosrc.Module + "/internal/testutil/appfixture",
}

func TestAppImportIsolated(t *testing.T) {
	gosrc.Walk(t, moduleRoot, 100, nil, func(f gosrc.File) {
		external := f.Test && strings.HasSuffix(f.AST.Name.Name, "_test")
		if external || gosrc.Under(f.Pkg, appimportPkg) || under(f.Pkg, appimportUsers) {
			return
		}
		for _, p := range gosrc.Imports(f) {
			if gosrc.Under(p, appimportPkg) {
				t.Errorf("%s imports %s: only the engine's wiring knows the Mac app's import", f.Rel, p)
			}
		}
	})
}
