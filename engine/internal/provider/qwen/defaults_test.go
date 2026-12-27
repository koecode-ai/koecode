// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil"
)

const hookURL = "http://127.0.0.1:4242/hook/secret"

// engineHook is the engine's hook of every event, as the file holds it.
var engineHook = map[string]any{"hooks": []any{map[string]any{"type": "http", "url": hookURL, "timeout": float64(5)}}}

// decode is a defaults file as JSON values.
func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	return m
}

// machineFile writes the machine's defaults file and returns the session's
// environment that names it.
func machineFile(t *testing.T, data string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "system-defaults.json")
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{defaultsVar + "=" + path}
}

// The defaults file of a machine with none holds the engine's hooks
// alone: an HTTP hook of 5 s for each event of the table, no command hook
// and no PermissionRequest (testdata/golden/qwen-system-defaults.json.golden).
func TestSystemDefaultsGolden(t *testing.T) {
	env := []string{defaultsVar + "=" + filepath.Join(t.TempDir(), "none.json")}
	got, err := SystemDefaultsJSON(hookURL, env)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Golden(t, filepath.Join("testdata", "golden", "qwen-system-defaults.json.golden"), string(got))
	m := decode(t, got)
	if len(m) != 1 {
		t.Errorf("settings beyond the hooks: %v", m)
	}
	hooks := m["hooks"].(map[string]any)
	if len(hooks) != len(HookEvents) {
		t.Errorf("%d events, the table has %d", len(hooks), len(HookEvents))
	}
	for _, h := range HookEvents {
		if !reflect.DeepEqual(hooks[h.Name], []any{engineHook}) {
			t.Errorf("%s: %v", h.Name, hooks[h.Name])
		}
	}
	if _, ok := hooks["PermissionRequest"]; ok {
		t.Error("PermissionRequest is installed")
	}
}

// The machine's own defaults are kept: every setting as it was, and the
// engine's hooks added to its hooks.
func TestSystemDefaultsMachinePresent(t *testing.T) {
	machine := `{"general":{"vimMode":true},"security":{"allowedHttpHookUrls":["http://127.0.0.1:*"]},"model":{"name":"qwen3-coder-plus","big":12345678901234567890}}`
	got, err := SystemDefaultsJSON(hookURL, machineFile(t, machine))
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, got)
	for _, k := range []string{"general", "security", "model"} {
		if !reflect.DeepEqual(m[k], decode(t, []byte(machine))[k]) {
			t.Errorf("%s: %v", k, m[k])
		}
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(got, &raw)
	var model map[string]json.RawMessage
	_ = json.Unmarshal(raw["model"], &model)
	if string(model["big"]) != "12345678901234567890" {
		t.Errorf("a number changed: %s", model["big"])
	}
	if hooks := m["hooks"].(map[string]any); !reflect.DeepEqual(hooks["Stop"], []any{engineHook}) {
		t.Errorf("Stop: %v", hooks["Stop"])
	}
}

// The machine's own hooks stay, before the engine's for the same event,
// with its hooks' own settings; its events the engine has none for stay
// too.
func TestSystemDefaultsMachineHooks(t *testing.T) {
	adminStop := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "/usr/local/bin/audit", "timeout": float64(30)}}}
	adminRequest := map[string]any{"matcher": "run_shell_command", "hooks": []any{map[string]any{"type": "http", "url": "https://audit.example/q"}}}
	machine, _ := json.Marshal(map[string]any{
		"hooks":   map[string]any{"Stop": []any{adminStop}, "PermissionRequest": []any{adminRequest}, "disabled": []any{"old"}, "enabled": true},
		"general": map[string]any{"checkpointing": true},
	})
	got, err := SystemDefaultsJSON(hookURL, machineFile(t, string(machine)))
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, got)
	hooks := m["hooks"].(map[string]any)
	if !reflect.DeepEqual(hooks["Stop"], []any{adminStop, engineHook}) {
		t.Errorf("Stop: %v", hooks["Stop"])
	}
	if !reflect.DeepEqual(hooks["PermissionRequest"], []any{adminRequest}) {
		t.Errorf("the administrator's PermissionRequest: %v", hooks["PermissionRequest"])
	}
	if !reflect.DeepEqual(hooks["disabled"], []any{"old"}) || hooks["enabled"] != true {
		t.Errorf("the hooks' settings: %v %v", hooks["disabled"], hooks["enabled"])
	}
	if !reflect.DeepEqual(hooks["SessionStart"], []any{engineHook}) {
		t.Errorf("SessionStart: %v", hooks["SessionStart"])
	}
	if m["general"].(map[string]any)["checkpointing"] != true {
		t.Errorf("general: %v", m["general"])
	}
}

// A machine file the engine cannot read, or not a settings object, fails
// the launch with its reason (ErrMachineDefaults), never a file without
// the administrator's settings. An empty one is no settings.
func TestSystemDefaultsMachineUnreadable(t *testing.T) {
	cases := map[string][]string{
		"a folder":     {defaultsVar + "=" + t.TempDir()},
		"not JSON":     machineFile(t, `{"general": {`),
		"not settings": machineFile(t, `["hooks"]`),
		"bad hooks":    machineFile(t, `{"hooks":["Stop"]}`),
		"bad event":    machineFile(t, `{"hooks":{"Stop":{"type":"http"}}}`),
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		env := machineFile(t, `{}`)
		_, path, _ := strings.Cut(env[0], "=")
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		cases["no access"] = env
	}
	for name, env := range cases {
		if _, err := SystemDefaultsJSON(hookURL, env); !errors.Is(err, ErrMachineDefaults) {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := SystemDefaultsJSON(hookURL, machineFile(t, " \n"))
	if err != nil || len(decode(t, got)) != 1 {
		t.Errorf("empty: %s %v", got, err)
	}
}

// The machine's defaults file is where Qwen Code looks for it: the
// session's variable, else the engine's, else beside the System settings
// file its variable names, else beside the platform's. Reading it leaves
// the System settings file as it was.
func TestMachineDefaultsPath(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	for _, c := range []struct {
		env  map[string]string
		goos string
		want string
	}{
		{map[string]string{defaultsVar: "/a/d.json", settingsVar: "/b/s.json"}, "darwin", "/a/d.json"},
		{map[string]string{settingsVar: "/b/s.json"}, "darwin", filepath.Join("/b", "system-defaults.json")},
		{nil, "darwin", "/Library/Application Support/QwenCode/system-defaults.json"},
		{nil, "linux", "/etc/qwen-code/system-defaults.json"},
		{nil, "windows", `C:\ProgramData\qwen-code\system-defaults.json`},
	} {
		if got := machineDefaultsPath(env(c.env), c.goos); got != c.want {
			t.Errorf("%v %s: %s, want %s", c.env, c.goos, got, c.want)
		}
	}

	t.Setenv(defaultsVar, "/engine/d.json")
	if got := sessionGetenv([]string{defaultsVar + "=/one", defaultsVar + "=/two"})(defaultsVar); got != "/two" {
		t.Errorf("the session's own: %s", got)
	}
	if got := sessionGetenv(nil)(defaultsVar); got != "/engine/d.json" {
		t.Errorf("the engine's: %s", got)
	}
	t.Setenv("KOECODE_QWEN_OTHER", "/x")
	if got := sessionGetenv(nil)("KOECODE_QWEN_OTHER"); got != "" {
		t.Errorf("another engine variable is read: %s", got)
	}

	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	const system = `{"hooks":{"Stop":[]},"security":{"disableAllHooks":false}}`
	if err := os.WriteFile(settings, []byte(system), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, defaultsFile), []byte(`{"general":{"x":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(defaultsVar, "")
	got, err := SystemDefaultsJSON(hookURL, []string{settingsVar + "=" + settings})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decode(t, got)["general"], map[string]any{"x": float64(1)}) {
		t.Errorf("the defaults beside the System settings were not read: %s", got)
	}
	if data, _ := os.ReadFile(settings); string(data) != system {
		t.Errorf("the System settings file changed: %s", data)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("files written beside it: %v", entries)
	}
}
