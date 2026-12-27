// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/selfcmd"
)

// The event table gives a CLI the hooks its version knows: a row with no
// Since goes to every version, one with Since only to that version or
// later, and none to a CLI whose version was not read.
func TestHooksFor(t *testing.T) {
	events := []HookSpec{{Name: "A"}, {Name: "B", Since: agentkit.Version("1.2.0")}, {Name: "C"}}
	for _, c := range []struct {
		v    agentkit.Version
		want []string
	}{
		{agentkit.Version("1.1.9"), []string{"A", "C"}},
		{agentkit.Version("1.2.0"), []string{"A", "B", "C"}},
		{agentkit.Version(""), []string{"A", "C"}},
	} {
		if got := HooksFor(events, c.v); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.v, got, c.want)
		}
	}
}

// Each event gets one hook: a POST to the route, or the engine's command
// hook for an event the CLI takes only from a command, with its matcher
// and the install's timeout.
func TestHookInstallHooks(t *testing.T) {
	const url = "http://127.0.0.1:1/hook/s"
	install := HookInstall{Timeout: 7, CommandOnly: []string{"Start"}, Matchers: map[string]string{"Note": ".*"}}
	events := []HookSpec{{Name: "Start"}, {Name: "Note"}, {Name: "Stop"}, {Name: "Later", Since: agentkit.Version("9.0.0")}}
	got, err := install.Hooks(url, events, agentkit.Version("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := selfcmd.HookCommand(url)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]HookMatcher{
		"Start": {{Hooks: []HookHandler{{Type: "command", Command: cmd, Timeout: 7}}}},
		"Note":  {{Matcher: ".*", Hooks: []HookHandler{{Type: "http", URL: url, Timeout: 7}}}},
		"Stop":  {{Hooks: []HookHandler{{Type: "http", URL: url, Timeout: 7}}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hooks = %+v, want %+v", got, want)
	}
	// An agent with no command-only event gets HTTP hooks alone.
	got, err = HookInstall{Timeout: 5}.Hooks(url, events[:3], agentkit.Version(""))
	if err != nil {
		t.Fatal(err)
	}
	for name, ms := range got {
		if len(ms) != 1 || len(ms[0].Hooks) != 1 || ms[0].Hooks[0].Type != "http" {
			t.Errorf("%s: %+v", name, ms)
		}
	}
}

// The file is the session's own: under the install's folder of the state
// directory, 0600 in a 0700 folder, named by a session id that cannot
// leave it, and gone with Remove (twice is no error).
func TestHookInstallFile(t *testing.T) {
	state := t.TempDir()
	install := HookInstall{Dir: "agent-hooks"}
	path, err := install.Write(state, "S1", []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(state, "agent-hooks", "S1.json") || path != install.Path(state, "S1") {
		t.Fatalf("path = %s", path)
	}
	if data, _ := os.ReadFile(path); string(data) != "{}" {
		t.Errorf("file holds %q", data)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no POSIX modes: a file takes its folder's access list.
	if fi.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("file mode = %v", fi.Mode().Perm())
	}
	if di, _ := os.Stat(filepath.Dir(path)); di.Mode().Perm() != 0o700 && runtime.GOOS != "windows" {
		t.Errorf("dir mode = %v", di.Mode().Perm())
	}
	for _, bad := range []string{"", "../x", "a/b", ".hidden"} {
		if _, err := install.Write(state, bad, nil); err == nil {
			t.Errorf("session id %q accepted", bad)
		}
	}
	for range 2 {
		if err := install.Remove(state, "S1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}

// An install that gives each session a folder keeps the file in it, both
// private (0700, 0600), and its Remove takes the folder with whatever the
// session put beside the file; other sessions' folders stay.
func TestHookInstallFolder(t *testing.T) {
	state := t.TempDir()
	install := HookInstall{Dir: "agent-sessions", File: "defaults.json"}
	path, err := install.Write(state, "S1", []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(state, "agent-sessions", "S1")
	if path != filepath.Join(folder, "defaults.json") || install.Folder(state, "S1") != folder {
		t.Fatalf("path = %s, folder %s", path, install.Folder(state, "S1"))
	}
	for _, dir := range []string{filepath.Dir(folder), folder} {
		if di, err := os.Stat(dir); err != nil || (di.Mode().Perm() != 0o700 && runtime.GOOS != "windows") {
			t.Errorf("%s: %v %v", dir, di.Mode(), err)
		}
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("file mode = %v", fi.Mode().Perm())
	}
	if err := os.WriteFile(filepath.Join(folder, "input.jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := install.Write(state, "S2", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "..", "a/b"} {
		if err := install.Remove(state, bad); err == nil {
			t.Errorf("session id %q removed", bad)
		}
	}
	for range 2 {
		if err := install.Remove(state, "S1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if _, err := os.Stat(install.Path(state, "S2")); err != nil {
		t.Errorf("another session's file went: %v", err)
	}
}
