// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

// terminalEnvSteps creates a terminal that prints its KC_LOGIN and the
// request's KC_REQ, and reads its output once it exited.
func terminalEnvSteps(t *testing.T) []script.Step {
	return []script.Step{
		{Request: &script.Request{Method: "terminal/create", Params: programRequest(t, []string{"env"}, 0, "KC_REQ=req")}},
		{Request: &script.Request{Method: "terminal/wait_for_exit", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/output", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/release", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
	}
}

// TestTerminalServerEnv: the agent's terminals start from the environment
// its server was started with, plus the request's variables; the login
// shell's environment is read once, for the server's start, and not again
// for the session's terminals. The login shell is a stub that
// logs each environment lookup and gives each its own KC_LOGIN.
func TestTerminalServerEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no login shell: the user's environment is read from the registry, for every start")
	}
	steps := terminalEnvSteps(t)
	r := newRig(t, script.Script{Turns: []script.Turn{
		{Steps: append(append([]script.Step(nil), steps...), steps...)},
		{Steps: steps},
	}})
	dir := t.TempDir()
	lookups := filepath.Join(dir, "lookups")
	shell := filepath.Join(dir, "sh")
	stub := "#!/bin/sh\n" +
		"case \"$*\" in *koecode-env-*) echo lookup >> '" + lookups + "' ;; esac\n" +
		"KC_LOGIN=login-$$; export KC_LOGIN\n" +
		"exec /bin/sh \"$@\"\n"
	if err := os.WriteFile(shell, []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	r.p.Opts.Shell = shell

	s := r.mustOpen(provider.SessionConfig{})
	prompt(t, s, "run")
	prompt(t, s, "again")

	login := ""
	for _, v := range s.agentServer().Env {
		if l, ok := strings.CutPrefix(v, "KC_LOGIN="); ok {
			login = l
		}
	}
	if login == "" {
		t.Fatal("the server's environment is not the login shell's")
	}
	outs := script.Answers(t, r.log, "terminal/output")
	if len(outs) != 3 {
		t.Fatalf("terminal/output answered %d times, want 3: %+v", len(outs), outs)
	}
	for i, o := range outs {
		var res struct {
			Output string `json:"output"`
		}
		if err := json.Unmarshal(o.Result, &res); err != nil {
			t.Fatal(err)
		}
		if want := login + ":req"; res.Output != want {
			t.Errorf("terminal %d printed %q, want %q (the server's environment and the request's)", i+1, res.Output, want)
		}
	}
	b, err := os.ReadFile(lookups)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "lookup"); n != 1 {
		t.Errorf("the login shell's environment was read %d times, want 1 (the server's start)", n)
	}
}

// TestTerminalCommandLine: a terminal/create with no args is a command
// line, run by the shell, as Grok Build sends every command (measured with
// 1.0.106: `/bin/bash -lc '…'` whole in command). Run as a program's path,
// the whole line fails with «no such file or directory». One with args is
// still the program and its arguments.
func TestTerminalCommandLine(t *testing.T) {
	run := func(params string) []script.Step {
		return []script.Step{
			{Request: &script.Request{Method: "terminal/create", Params: json.RawMessage(params)}},
			{Request: &script.Request{Method: "terminal/wait_for_exit", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
			{Request: &script.Request{Method: "terminal/output", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		}
	}
	// A line of two commands, which only a shell runs, the same in sh,
	// Git Bash and PowerShell; the variable is the request's.
	exe := testProgram(t)
	line, _ := json.Marshal(map[string]any{"command": exe + " made; " + exe + " printf line", "cwd": "{{cwd}}",
		"env": []map[string]string{{"name": envProgram, "value": "1"}}})
	steps := append(run(string(line)),
		run(string(programRequest(t, []string{"printf", "%s-%s", "a b", "c"}, 0)))...)
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: append(steps, script.Step{Text: "done"})}}})
	s := r.mustOpen(provider.SessionConfig{})
	prompt(t, s, "run")
	outs := script.Answers(t, r.log, "terminal/output")
	if len(outs) != 2 {
		t.Fatalf("terminal/output answered %d times, want 2: %+v", len(outs), outs)
	}
	for i, want := range []string{"line", "a b-c"} {
		var res struct {
			Output     string `json:"output"`
			ExitStatus *struct {
				ExitCode *int `json:"exitCode"`
			} `json:"exitStatus"`
		}
		if err := json.Unmarshal(outs[i].Result, &res); err != nil {
			t.Fatal(err)
		}
		if res.Output != want || res.ExitStatus == nil || res.ExitStatus.ExitCode == nil || *res.ExitStatus.ExitCode != 0 {
			t.Errorf("terminal %d: %s, want %q and exit 0", i+1, outs[i].Result, want)
		}
	}
	if b, err := os.ReadFile(filepath.Join(r.Cwd, "made.txt")); err != nil || string(b) != "grok\n" {
		t.Errorf("the command line's file: %q, %v", b, err)
	}
}
