// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"strconv"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

// A plan agent on Codex, through the common runner: the thread and every
// turn run with no sandbox (on-request + danger-full-access, as Claude
// Code's plan agents run its Bash), so a build reaches the user's caches
// and processes as a terminal does; its role's KoeCode tool
// (finish_step) runs at once, one outside its role is declined at once,
// and so is any approval Codex still asks: nothing waits for a person.
func TestPrintRunnerPlanAgent(t *testing.T) {
	elicit := func(id int, tool string) string {
		return `{"kind":"server","message":{"id":` + strconv.Itoa(id) + `,"method":"mcpServer/elicitation/request","params":{"threadId":"{{thread}}","turnId":"t1","serverName":"koecode","mode":"form","message":"Allow?","requestedSchema":{"type":"object","properties":{}},"_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"` + tool + `","tool_params":{"outcome":"done"}}}}}`
	}
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		elicit(30, "finish_step"),
		elicit(31, "start_process"),
		// The turn ends once the last request is answered: a job that ends
		// first would leave that answer out of the log.
		`{"kind":"client","message":{"id":31,"result":{}}}`,
		`{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed","error":null}}}}`,
	)
	r := newRig(t, rec)
	exit := r.RunJob(r.PrintRunner(r.p), provider.PrintJob{
		ID: "job-1", Role: "worker", Prompt: "build it", Agent: string(Kind), Timeout: time.Minute,
		AllowedTools: []string{"mcp__koecode__finish_step"},
	}, nil)
	if exit.Failure != "" {
		t.Fatalf("exit %+v", exit)
	}
	if got := result(t, answer(t, r.log, "30")); got != `{"action":"accept","content":{}}` {
		t.Errorf("finish_step answered %s", got)
	}
	if got := result(t, answer(t, r.log, "31")); got != `{"action":"decline"}` {
		t.Errorf("start_process answered %s", got)
	}
	start := r.params("thread/start", 0)
	if start["approvalPolicy"] != "on-request" || start["sandbox"] != "danger-full-access" || start["approvalsReviewer"] != nil {
		t.Errorf("thread/start %v", start)
	}
	turn := r.params("turn/start", 0)
	if sb, _ := turn["sandboxPolicy"].(map[string]any); turn["approvalPolicy"] != "on-request" || len(sb) != 1 || sb["type"] != "dangerFullAccess" {
		t.Errorf("turn/start approvalPolicy %v sandboxPolicy %v", turn["approvalPolicy"], turn["sandboxPolicy"])
	}
}

// The approvals a plan agent's Codex still asks (a command, a file) are
// declined at once, never shown (recording of the real server).
func TestPrintRunnerPlanAgentDeclinesApprovals(t *testing.T) {
	r := newRig(t, "command_edit")
	exit := r.RunJob(r.PrintRunner(r.p), provider.PrintJob{ID: "job-2", Prompt: "write", Agent: string(Kind), Timeout: time.Minute}, nil)
	if exit.Failure != "" {
		t.Fatalf("exit %+v", exit)
	}
	for _, id := range []string{"1", "2"} {
		if got := result(t, answer(t, r.log, id)); got != `{"decision":"decline"}` {
			t.Errorf("request %s answered %s", id, got)
		}
	}
}
