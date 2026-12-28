// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
)

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &out, stderr: &errb}
	code = dispatch(env, args)
	return code, out.String(), errb.String()
}

func TestVersionJSON(t *testing.T) {
	defer func(old string) { appBuild = old }(appBuild)
	for _, build := range []string{"", "30005"} {
		appBuild = build
		code, out, _ := runCLI("version", "--json")
		var report struct {
			Version, OS, Arch string
			Build             json.Number
		}
		if code != 0 || json.Unmarshal([]byte(out), &report) != nil || report.Version != "dev" ||
			report.OS != runtime.GOOS || report.Arch != runtime.GOARCH || report.Build.String() != build {
			t.Fatalf("build %q: %d %q", build, code, out)
		}
	}
}

func TestVersion(t *testing.T) {
	data := t.TempDir()
	code, out, _ := runCLI("version", "--data-dir", data)
	if code != 0 || !strings.HasPrefix(out, "koecode dev (") || !strings.Contains(out, "protocol 5 (min 5)") || !strings.Contains(out, "engine_id: none yet") {
		t.Fatalf("code %d, out %q", code, out)
	}
	dirs, err := platform.DefaultDirs(data)
	if err != nil {
		t.Fatal(err)
	}
	id, err := identity.LoadOrCreate(dirs.Config, "motor")
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCLI("version", "--data-dir", data)
	if code != 0 || !strings.Contains(out, "engine_id "+id.EngineID()) {
		t.Fatalf("code %d, out %q", code, out)
	}
	if code, _, _ := runCLI("--version"); code != 0 {
		t.Fatalf("--version: code %d", code)
	}
}

func TestEveryCommandIsRegistered(t *testing.T) {
	want := []string{"serve", "pair", "status", "doctor", "devices", "alerts", "mcp", "update", "service", "run", "client", "version"}
	_, out, _ := runCLI("help")
	for _, name := range want {
		if !strings.Contains(out, "  "+name+" ") {
			t.Errorf("help does not list %s:\n%s", name, out)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	if code, _, _ := runCLI("nope"); code != 2 {
		t.Errorf("code %d, want 2", code)
	}
	if code, _, _ := runCLI(); code != 2 {
		t.Errorf("no args: code %d, want 2", code)
	}
}

func TestRunFlags(t *testing.T) {
	var errb bytes.Buffer
	env := &cliEnv{hooks: testHooks, stderr: &errb}
	o, err := parseRunFlags(env, []string{"--cwd", "/tmp/p", "--resume", "abc", "--permission-mode", "plan", "--data-dir", "/tmp/d", "--verbose"})
	if err != nil {
		t.Fatal(err)
	}
	if o.cwd != "/tmp/p" || o.resume != "abc" || o.permissionMode != "plan" || o.dataDir != "/tmp/d" || !o.verbose {
		t.Errorf("got %+v", o)
	}
}

// TestHelpNamesTheSubcommands: --help of a command with subcommands names
// them, so the README's commands can be checked against the binary
// (scripts/docs-check.sh).
func TestHelpNamesTheSubcommands(t *testing.T) {
	for _, c := range []struct {
		args []string
		subs []string
	}{
		{[]string{"remote", "--help"}, []string{"koecode remote relay koecode|none|URL", "relay map URL"}},
		{[]string{"local-network", "--help"}, []string{"koecode local-network address HOST[:PORT]|none"}},
		{[]string{"devices", "--help"}, []string{"koecode devices list", "koecode devices revoke"}},
		{[]string{"alerts", "--help"}, []string{"koecode alerts status", "koecode alerts test"}},
		{[]string{"service", "--help"}, []string{"koecode service install", "koecode service uninstall", "koecode service status"}},
	} {
		_, out, errOut := runCLI(c.args...)
		for _, s := range c.subs {
			if !strings.Contains(out+errOut, s) {
				t.Errorf("%v does not name %q:\n%s%s", c.args, s, out, errOut)
			}
		}
	}
}
