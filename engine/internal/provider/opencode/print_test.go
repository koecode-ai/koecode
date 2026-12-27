// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// A plan agent's OpenCode permissions (PlanPermissions): every edit,
// command, web access and outside folder is asked, for the runner to answer
// by the rule; the KoeCode tools are denied by glob but its role's, allowed
// after it. The config uses them whatever the mode.
func TestPlanPermission(t *testing.T) {
	p := &provider.PlanPolicy{Dir: "/w", Tools: []string{"mcp__koecode__finish_step", "Read"}}
	b, _ := json.Marshal(PlanPermissions(p))
	want := `[{"action":"edit","resource":"*","effect":"ask"},{"action":"shell","resource":"*","effect":"ask"},` +
		`{"action":"webfetch","resource":"*","effect":"ask"},{"action":"websearch","resource":"*","effect":"ask"},` +
		`{"action":"external_directory","resource":"*","effect":"ask"},{"action":"koecode_*","resource":"*","effect":"deny"},` +
		`{"action":"koecode_finish_step","resource":"*","effect":"allow"}]`
	if string(b) != want {
		t.Errorf("permission %s, want %s", b, want)
	}
	b, _ = ServerConfig{PermissionMode: "acceptEdits", PlanAgent: p}.JSON()
	if !strings.Contains(string(b), `{"action":"koecode_*","resource":"*","effect":"deny"}`) || strings.Contains(string(b), `"effect":"allow"},{"action":"edit"`) {
		t.Errorf("config %s", b)
	}
}

// A plan agent on OpenCode, through the common runner: the command it asks
// to run (in its worktree) is answered at once, and the turn ends with the
// agent's reply (a recording of the real server).
func TestPrintRunnerPlanAgent(t *testing.T) {
	r := &rig{Rig: providertest.NewRig(t)}
	r.env, r.log = script.Env(r.Base, "permission")
	r.p = New(Options{Executable: script.Build(t), Shell: "/bin/sh", Env: r.env, StartTimeout: 10 * time.Second})
	exit := r.RunJob(r.PrintRunner(r.p), provider.PrintJob{ID: "job-1", Role: "worker", Prompt: "[bash] Run echo hi.", Agent: "opencode", Timeout: time.Minute}, nil)
	if exit.Failure != "" {
		t.Fatalf("exit %+v", exit)
	}
	log, err := os.ReadFile(r.log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), `/reply`) || !strings.Contains(string(log), `"decision":"once"`) {
		t.Errorf("the permission was not answered once:\n%s", log)
	}
}
