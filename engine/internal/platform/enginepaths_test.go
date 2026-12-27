// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// enginePaths is the monorepo's one table of the engine's folders and
// local address on each system (assets/engine-paths/cases.json), which the
// desktop app's tests read too: read where it is, never a copy.
type enginePaths struct {
	Dirs []struct {
		System       string            `json:"system"`
		Home         string            `json:"home"`
		LocalAppData string            `json:"localAppData"`
		Env          map[string]string `json:"env"`
		State        string            `json:"state"`
		Socket       string            `json:"socket"`
		Pipe         string            `json:"pipe"`
	} `json:"dirs"`
	Pipes []struct {
		Address string `json:"address"`
		Pipe    string `json:"pipe"`
	} `json:"pipes"`
}

func readEnginePaths(t *testing.T) enginePaths {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "assets", "engine-paths", "cases.json"))
	if err != nil {
		t.Fatalf("the shared table: %v", err)
	}
	var table enginePaths
	if err := json.Unmarshal(data, &table); err != nil {
		t.Fatalf("the shared table: %v", err)
	}
	if len(table.Dirs) == 0 || len(table.Pipes) == 0 {
		t.Fatal("the shared table has no cases")
	}
	return table
}

// The state folder of each case of the shared table is resolveDirs', and
// its socket is engine.sock in it (the engine's SocketName). A case's paths are written with its
// system's separator, so each system checks the cases written with its own:
// Windows' on Windows, macOS' and Linux's elsewhere.
func TestEnginePathsDirs(t *testing.T) {
	goos := map[string]string{"macos": "darwin", "linux": "linux", "windows": "windows"}
	checked := 0
	for _, c := range readEnginePaths(t).Dirs {
		system, ok := goos[c.System]
		if !ok {
			t.Errorf("unknown system %q", c.System)
			continue
		}
		if (system == "windows") != (runtime.GOOS == "windows") {
			continue
		}
		checked++
		home := c.Home
		if home == "" {
			// Windows' cases give the local application data folder, which
			// is in the user's profile: <profile>\AppData\Local.
			home = filepath.Dir(filepath.Dir(c.LocalAppData))
		}
		got, err := resolveDirs(system, "", home, c.LocalAppData, func(k string) string { return c.Env[k] })
		if err != nil {
			t.Errorf("%s %s: %v", c.System, home, err)
			continue
		}
		if got.State != c.State {
			t.Errorf("%s %s %v: state %q, want %q", c.System, home, c.Env, got.State, c.State)
		}
		if socket := filepath.Join(got.State, "engine.sock"); socket != c.Socket {
			t.Errorf("%s %s: socket %q, want %q", c.System, home, socket, c.Socket)
		}
		if c.Pipe != "" {
			if pipe := PipeName(c.Socket); pipe != c.Pipe {
				t.Errorf("%s: the pipe of %q is %q, want %q", c.System, c.Socket, pipe, c.Pipe)
			}
		}
	}
	if checked == 0 {
		t.Errorf("no case of this system (%s) in the shared table", runtime.GOOS)
	}
}

// The pipe each local address of the shared table names: a pipe's name as
// it is, a path by PipeName, text work that is the same on every system.
// (On Windows, LocalAddress first takes the path's folder as the system
// names it, which a junction tests in TestPipeOfFollowsTheFolder.)
func TestEnginePathsPipes(t *testing.T) {
	for _, c := range readEnginePaths(t).Pipes {
		got := c.Address
		if !IsPipeName(got) {
			got = PipeName(got)
		}
		if got != c.Pipe {
			t.Errorf("%q names %q, want %q", c.Address, got, c.Pipe)
		}
	}
}
