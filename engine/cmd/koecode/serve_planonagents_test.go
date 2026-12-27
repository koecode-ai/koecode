// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	fcscript "koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakekit"
	ocprovider "koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func planAgentCases(t *testing.T, agent, out string) string {
	t.Helper()
	cases := []fakekit.TurnCase{
		{When: []string{"Do step #"}, Out: out,
			Writes: []fakekit.TurnWrite{{Path: "{{cwd}}/" + agent + ".txt", Text: "built by " + agent + "\n"}},
			Calls:  []fakekit.TurnCall{{Name: "finish_step", Arguments: map[string]any{"outcome": "done", "done": agent, "deviations": "none", "doubts": "none", "next": "none"}}}},
	}
	if agent == "opencode" {
		cases[0].When = []string{"Your last action must be to call finish_step"}
		cases = append(cases, fakekit.TurnCase{When: []string{"Do step #"}, Out: out})
	}
	b, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), agent+"-cases.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return fakekit.EnvTurnCases + "=" + path
}

// turnTools are the KoeCode tools called in a fakekit.TurnCase's out, with
// the first line of the brief that called each and its answer.
func turnTools(t *testing.T, out string) []fakekit.TurnExchange {
	t.Helper()
	b, err := os.ReadFile(out)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var xs []fakekit.TurnExchange
	for _, line := range strings.Split(string(b), "\n") {
		var x fakekit.TurnExchange
		if json.Unmarshal([]byte(line), &x) == nil && (x.Tool != "" || x.Failure != "") {
			x.Prompt, _, _ = strings.Cut(x.Prompt, "\n")
			xs = append(xs, x)
		}
	}
	return xs
}

// calledBy says whether xs holds tool, accepted, called by a brief whose
// first line holds brief.
func calledBy(xs []fakekit.TurnExchange, tool, brief string) bool {
	for _, x := range xs {
		if x.Tool == tool && strings.Contains(x.Prompt, brief) && x.Failure == "" && !strings.Contains(string(x.Result), `"isError":true`) {
			return true
		}
	}
	return false
}

// agentPlanEngine is an engine whose plan agents run on the four kinds of
// agent, and where each records what it did.
type agentPlanEngine struct {
	r                          *serveRun
	c                          *testclient.KoeWire
	repo                       string
	claudeOut, codexOut, ocOut string
	geminiLog                  string
}

func startAgentPlanEngine(t *testing.T) *agentPlanEngine {
	t.Helper()
	dir := t.TempDir()
	e := &agentPlanEngine{
		repo:      filepath.Join(dir, "repo"),
		claudeOut: filepath.Join(dir, "claude-mcp.jsonl"),
		codexOut:  filepath.Join(dir, "codex-mcp.jsonl"),
		ocOut:     filepath.Join(dir, "opencode-mcp.jsonl"),
	}
	data := t.TempDir()
	planRepo(t, e.repo, "claude", "codex", "opencode", "gemini")
	logAgentCalls(t, e.claudeOut)
	t.Cleanup(func() {
		if t.Failed() {
			for _, out := range []string{e.codexOut, e.ocOut} {
				for _, x := range turnTools(t, out) {
					t.Logf("%s %s (%s): %s %s", x.Client, x.Tool, x.Prompt, x.Result, x.Failure)
				}
			}
		}
	})
	// Codex and OpenCode are built while go is still in the PATH.
	cx, _ := cxprovider.New(t, "", planAgentCases(t, "codex", e.codexOut))
	oc, _ := ocprovider.New(t, "", planAgentCases(t, "opencode", e.ocOut))
	path := newAgentPath(t)
	e.geminiLog = path.install(t, "gemini", script.Script{Turns: []script.Turn{
		{When: "Do step #", Steps: []script.Step{{MCP: &script.MCP{Calls: []script.MCPCall{
			{Name: "finish_step", Arguments: map[string]any{"outcome": "done", "done": "gemini", "deviations": "none", "doubts": "none", "next": "none"}}}}}}},
	}})
	claude := fcscript.Script{PrintMode: &fcscript.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []fcscript.PrintCase{
			{When: []string{"Do step #"}, Script: stepDone(e.claudeOut, "claude.txt", "built by claude\n")},
		},
	}}
	env := planRunEnv(t, data, filepath.Join(dir, "worktrees"), claude)
	e.r = startServeAt(t, data, e.repo, fcscript.Script{}, func(h *serveHooks) {
		env(h)
		path.hooks(h)
	}, []provider.Provider{cx, oc}...)
	e.c = e.r.dialKoeWire(t)
	return e
}

func TestServePlanOnEveryAgent(t *testing.T) {
	e := startAgentPlanEngine(t)
	plan := stepPlanOf(t, e.r, e.c, e.repo, []plans.StepInput{
		{Title: "Claude", Brief: "Build."}, {Title: "Codex", Brief: "Build.", Agent: "codex"}, {Title: "OpenCode", Brief: "Build.", Agent: "opencode"}, {Title: "Gemini", Brief: "Build.", Agent: "gemini"},
	})
	started := rpctest.Decode[koewire.PlanStartResult](t, e.c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	plan = waitPlanStatus(t, e.c, plan.ID, koewire.PlanStatusCompleted, 100*time.Second)

	planWT := plan.Run.Worktrees[0].Path
	for _, f := range []string{"claude.txt", "codex.txt", "opencode.txt"} {
		gitIn(t, planWT, "cat-file", "-e", started.Branch+":"+f)
	}

	// Who built and verified what.
	claude := readExchanges(t, e.claudeOut)
	var claudeBriefs []string
	for _, x := range claude {
		if x.Tool != "" {
			head, _, _ := strings.Cut(x.Prompt, "\n")
			claudeBriefs = append(claudeBriefs, x.Tool+": "+head)
		}
	}
	all := strings.Join(claudeBriefs, "\n")
	if !strings.Contains(all, "finish_step: Do step #1 «") || strings.Contains(all, "#2 «") || strings.Contains(all, "#3 «") || strings.Contains(all, "#4 «") {
		t.Errorf("Claude Code (no agent chosen) must finish step 1 only:\n%s", all)
	}
	// A fake writes its record of a call once it has the answer, which may
	// be after the engine went on: the records are waited for.
	calls := []struct{ out, tool, task string }{
		{e.codexOut, "finish_step", "Do step #2 «"},
		{e.ocOut, "finish_step", "Your last action must be to call finish_step"},
	}
	testutil.Eventually(t, "Codex's and OpenCode's accepted calls", 10*time.Second, func() bool {
		for _, c := range calls {
			if !calledBy(turnTools(t, c.out), c.tool, c.task) {
				return false
			}
		}
		return true
	})
	codex, oc := turnTools(t, e.codexOut), turnTools(t, e.ocOut)
	for _, x := range append(codex, oc...) {
		if strings.Contains(x.Prompt, "#1 «") || strings.Contains(x.Prompt, "#4 «") {
			t.Errorf("%s got another agent's brief: %s", x.Client, x.Prompt)
		}
	}
	var gemini []string
	for _, rec := range script.ReadLog(t, e.geminiLog) {
		if rec.MCP != nil && rec.MCP.Tool != "" {
			gemini = append(gemini, rec.MCP.Tool+" "+string(rec.MCP.Result)+rec.MCP.Failure)
		}
	}
	if g := strings.Join(gemini, "\n"); strings.Count(g, "finish_step") != 1 || strings.Contains(g, `"isError":true`) {
		t.Errorf("Gemini (ACP) must finish step 4 once each:\n%s", g)
	}
}
