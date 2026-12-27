// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// ask_user on a whole engine: a Codex session (fakecodex) and an ACP one
// (fakeacp as gemini) call the tool through the real `koecode mcp` the
// engine gave them; the question shows on the session as a pending
// question, a KoeWire client answers it with question.answer (or dismisses it
// with permission.answer, or cancels the turn) and the agent gets the
// answers, or «no answer», as the tool's result.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/testutil"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	fcscript "koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakekit"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The prompts whose turns call ask_user.
const (
	askTwo    = "Pregunta dos cosas"
	askCancel = "Pregunta y cancela"
	askACP    = "Pregunta por ACP"
	askReject = "Pregunta y descarta"
)

// askUserArgs are ask_user's arguments with the questions given as
// question, options…
func askUserArgs(qs ...[]string) map[string]any {
	list := make([]any, 0, len(qs))
	for _, q := range qs {
		opts := make([]any, 0, len(q)-1)
		for _, o := range q[1:] {
			opts = append(opts, map[string]any{"label": o})
		}
		list = append(list, map[string]any{"question": q[0], "options": opts})
	}
	return map[string]any{"questions": list}
}

var (
	dbQuestion  = []string{"Which database?", "Postgres", "SQLite"}
	runQuestion = []string{"Run the migrations?", "Yes", "No"}
)

// askResult is ask_user's result as the agent got it.
type askResult struct {
	Answered bool `json:"answered"`
	Answers  []struct {
		Question string `json:"question"`
		Answer   string `json:"answer"`
	} `json:"answers"`
	Context string `json:"context"`
	tools   []string
}

// parseAskCall reads ask_user's exchange from an MCP result: the tool's
// text, decoded; with tools/list's names too when list is set.
func parseAskCall(t *testing.T, list, call json.RawMessage) askResult {
	t.Helper()
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(call, &res); err != nil || len(res.Content) != 1 || res.IsError {
		t.Fatalf("ask_user's result %s (%v)", call, err)
	}
	var out askResult
	if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
		t.Fatalf("ask_user's text %q: %v", res.Content[0].Text, err)
	}
	var tl struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if json.Unmarshal(list, &tl) == nil {
		for _, x := range tl.Tools {
			out.tools = append(out.tools, x.Name)
		}
	}
	return out
}

// codexAsk is ask_user's exchange of the fakecodex turn for prompt, once
// the call has its answer.
func codexAsk(t *testing.T, out, prompt string) askResult {
	t.Helper()
	var list, call json.RawMessage
	testutil.Eventually(t, "ask_user's result for "+prompt, 20*time.Second, func() bool {
		b, _ := os.ReadFile(out)
		list, call = nil, nil
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var x fakekit.TurnExchange
			if json.Unmarshal([]byte(line), &x) != nil || x.Prompt != prompt {
				continue
			}
			if x.Failure != "" || len(x.Error) > 0 {
				t.Fatalf("MCP %s %s: %s %s", x.Method, x.Tool, x.Failure, x.Error)
			}
			switch {
			case x.Method == "tools/list":
				list = x.Result
			case x.Method == "tools/call" && x.Tool == catalog.AskUserTool:
				call = x.Result
			}
		}
		return call != nil
	})
	return parseAskCall(t, list, call)
}

// acpAsk is the n-th (from 0) ask_user exchange of fakeacp's log.
func acpAsk(t *testing.T, log string, n int) askResult {
	t.Helper()
	var list, call json.RawMessage
	testutil.Eventually(t, "fakeacp's ask_user result", 20*time.Second, func() bool {
		list, call = nil, nil
		calls := 0
		for _, x := range fakeacp.MCPExchanges(t, log) {
			if x.Failure != "" || len(x.Error) > 0 {
				t.Fatalf("MCP %s %s: %s %s", x.Method, x.Tool, x.Failure, x.Error)
			}
			switch {
			case x.Method == "tools/list":
				list = x.Result
			case x.Method == "tools/call" && x.Tool == catalog.AskUserTool:
				if calls == n {
					call = x.Result
				}
				calls++
			}
		}
		return call != nil
	})
	return parseAskCall(t, list, call)
}

// waitQuestion waits until session id shows a pending question whose first
// text is text, as a KoeWire client sees it in session.list.
func waitQuestion(t *testing.T, c *testclient.KoeWire, id, text string) koewire.PendingPermission {
	t.Helper()
	var pp *koewire.PendingPermission
	testutil.Eventually(t, "the question "+text, 20*time.Second, func() bool {
		list := rpctest.Decode[koewire.SessionListResult](t, c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
		i := slices.IndexFunc(list.Sessions, func(s koewire.Session) bool { return s.ID == id })
		if i < 0 {
			return false
		}
		s := list.Sessions[i]
		pp = s.PendingPermission
		return s.Activity == koewire.SessionActivityWaitingPermission && pp != nil && pp.Question != nil &&
			len(pp.Question.Questions) > 0 && pp.Question.Questions[0].Question == text
	})
	return *pp
}

func sendPrompt(t *testing.T, c *testclient.KoeWire, id, msg, text string) {
	t.Helper()
	rpctest.Decode[koewire.SessionSendResult](t, c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: msg, Text: text}))
}

// openRequest is the id of the request session id shows.
func openRequest(t *testing.T, r *serveRun, id string) string {
	t.Helper()
	s, _ := r.engine.mgr.Session(id)
	if s.PendingPermission == nil {
		t.Fatalf("no request open in %s", id)
	}
	return s.PendingPermission.RequestID
}

func answerQuestion(t *testing.T, r *serveRun, c *testclient.KoeWire, id string, q, o int64) {
	t.Helper()
	if res := c.Call(koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: openRequest(t, r, id), QuestionIndex: q, OptionIndex: o}); res.Error != nil {
		t.Fatalf("question.answer %d/%d: %+v", q, o, res.Error)
	}
}

// waitIdle waits until session id's turn has ended with nothing pending.
func waitIdle(t *testing.T, r *serveRun, id, what string) {
	t.Helper()
	waitShow(t, r, id, what, func(x koewire.Session) bool {
		return client.Ready(&x) && x.Activity == koewire.SessionActivityIdle && x.PendingPermission == nil
	})
}

// TestServeAskUser: Codex and an ACP agent
// list ask_user and ask through it; two questions are answered one after
// the other, a cancel and a dismissal give «no answer», and each session
// is idle again with no card left.
func TestServeAskUser(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	dir := t.TempDir()
	out := filepath.Join(dir, "mcp.jsonl")
	cx, _ := cxprovider.New(t, "", turnCases(t, dir, "codex",
		fakekit.TurnCase{When: []string{askTwo}, Out: out,
			Calls: []fakekit.TurnCall{{Name: catalog.AskUserTool, Arguments: askUserArgs(dbQuestion, runQuestion)}}},
		fakekit.TurnCase{When: []string{askCancel}, Out: out,
			Calls: []fakekit.TurnCall{{Name: catalog.AskUserTool, Arguments: askUserArgs(dbQuestion)}}}))
	path := newAgentPath(t)
	acpLog := path.install(t, "gemini", fakeacp.Script{Turns: []fakeacp.Turn{
		{When: askACP, Steps: []fakeacp.Step{{MCP: &fakeacp.MCP{Calls: []fakeacp.MCPCall{
			{Name: catalog.AskUserTool, Arguments: askUserArgs(runQuestion)}}}}, {Text: "ok"}}},
		{When: askReject, Steps: []fakeacp.Step{{MCP: &fakeacp.MCP{Calls: []fakeacp.MCPCall{
			{Name: catalog.AskUserTool, Arguments: askUserArgs(dbQuestion)}}}}, {Text: "ok"}}},
	}})
	r := startServeAt(t, t.TempDir(), t.TempDir(), fcscript.Script{}, path.hooks, cx)
	c := r.dialKoeWire(t)
	clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	codexS := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "codex-s", "--provider", "codex")
	proj := client.Deref(codexS.ProjectID)
	gemini := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj, Name: ptrTo("gemini-s"), Agent: ptrTo("gemini")})
	for _, s := range []koewire.Session{codexS, gemini} {
		waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })
		if x, _ := r.engine.mgr.Session(s.ID); !slices.Contains(x.ProviderCapabilities, koewire.ProviderCapabilityAskUserQuestion) {
			t.Errorf("%s without ask_user_question: %v", x.Name, x.ProviderCapabilities)
		}
	}

	// Codex: two questions, answered one after the other.
	sendPrompt(t, c, codexS.ID, "M1", askTwo)
	pp := waitQuestion(t, c, codexS.ID, dbQuestion[0])
	if len(pp.Question.Questions) != 2 || pp.ToolUseID == nil || !strings.HasPrefix(*pp.ToolUseID, "koecode-ask-") {
		t.Fatalf("Codex's question %+v", pp)
	}
	answerQuestion(t, r, c, codexS.ID, 0, 1)
	answerQuestion(t, r, c, codexS.ID, 1, 0)
	got := codexAsk(t, out, askTwo)
	if !slices.Contains(got.tools, catalog.AskUserTool) {
		t.Errorf("Codex's tools/list without ask_user: %v", got.tools)
	}
	if !got.Answered || len(got.Answers) != 2 || got.Answers[0].Answer != "SQLite" || got.Answers[1].Answer != "Yes" ||
		got.Answers[0].Question != dbQuestion[0] {
		t.Fatalf("Codex's answers %+v", got)
	}
	waitIdle(t, r, codexS.ID, "Codex's turn over")

	// Codex: the turn cancelled while the question waits.
	sendPrompt(t, c, codexS.ID, "M2", askCancel)
	waitQuestion(t, c, codexS.ID, dbQuestion[0])
	if res := c.Call(koewire.MethodSessionCancel, &koewire.SessionCancelParams{SessionID: codexS.ID}); res.Error != nil {
		t.Fatalf("session.cancel %+v", res.Error)
	}
	if got := codexAsk(t, out, askCancel); got.Answered {
		t.Fatalf("answered after the cancel: %+v", got)
	}
	waitIdle(t, r, codexS.ID, "Codex's cancelled turn over")

	// ACP: one question answered, then one dismissed.
	sendPrompt(t, c, gemini.ID, "M3", askACP)
	waitQuestion(t, c, gemini.ID, runQuestion[0])
	answerQuestion(t, r, c, gemini.ID, 0, 1)
	got = acpAsk(t, acpLog, 0)
	if !slices.Contains(got.tools, catalog.AskUserTool) {
		t.Errorf("ACP's tools/list without ask_user: %v", got.tools)
	}
	if !got.Answered || len(got.Answers) != 1 || got.Answers[0].Answer != "No" {
		t.Fatalf("ACP's answer %+v", got)
	}
	waitIdle(t, r, gemini.ID, "ACP's turn over")

	sendPrompt(t, c, gemini.ID, "M4", askReject)
	waitQuestion(t, c, gemini.ID, dbQuestion[0])
	deny := koewire.PermissionAnswerParamsDecisionDeny
	if res := c.Call(koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: gemini.ID, RequestID: openRequest(t, r, gemini.ID), Decision: deny}); res.Error != nil {
		t.Fatalf("permission.answer deny %+v", res.Error)
	}
	if got := acpAsk(t, acpLog, 1); got.Answered {
		t.Fatalf("answered after the dismissal: %+v", got)
	}
	waitIdle(t, r, gemini.ID, "ACP's dismissed turn over")
}
