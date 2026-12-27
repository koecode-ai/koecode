// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// TestMain removes the test doubles the tests built (testbin). Started as
// a terminal's program (envProgram), the test binary is that program.
func TestMain(m *testing.M) {
	if os.Getenv(envProgram) != "" {
		os.Exit(runProgram(os.Args[1:]))
	}
	testbin.Main(m)
}

// rig is a provider whose one agent, "fake", is fakeacp playing a script.
type rig struct {
	*providertest.Rig
	p   *Provider
	log string
	// auto is the fake's Auto mode, for the sessions opened after it is
	// set.
	auto Auto
	// modeIDs are the fake's own mode ids (Agent.ModeIDs), for the
	// sessions opened after they are set.
	modeIDs []ModeID
	// command replaces the fake's binary as the agent's command, when set.
	command string
	// host is the sessions' provider.Host; nil is AllowAll.
	host provider.Host

	mu       sync.Mutex
	reported []provider.AgentLogin
	lastErr  koewire.Text
	// modes are the modes the sessions reported, in order.
	modes [][]koewire.PermissionMode
}

// newRig is a rig of the fake agent playing sc, with env added to its
// environment.
func newRig(t *testing.T, sc script.Script, env ...string) *rig {
	t.Helper()
	r := &rig{Rig: providertest.NewRig(t)}
	env, r.log = script.Env(t, r.Base, sc, env...)
	exe := script.Build(t)
	r.p = New(Options{
		Agents: func(_ context.Context, id string) (Agent, error) {
			if id != "fake" && id != "grok" && id != "antigravity" {
				return Agent{}, provider.AgentUnknownError(id)
			}
			command := exe
			if r.command != "" {
				command = r.command
			}
			return Agent{ID: id, Name: "Fake", Command: command, Args: []string{"--acp"}, Auto: r.auto, ModeIDs: r.modeIDs}, nil
		},
		Reported: func(_ string, login provider.AgentLogin, lastErr koewire.Text) {
			r.mu.Lock()
			r.reported = append(r.reported, login)
			r.lastErr = lastErr
			r.mu.Unlock()
		},
		ReportedModes: func(_ string, modes []koewire.PermissionMode) {
			r.mu.Lock()
			r.modes = append(r.modes, modes)
			r.mu.Unlock()
		},
		Shell: "/bin/sh", Env: env, StartTimeout: 10 * time.Second,
	})
	return r
}

func (r *rig) open(cfg provider.SessionConfig) (*session, error) {
	r.T.Helper()
	if cfg.Agent == "" {
		cfg.Agent = "fake"
	}
	ps, err := r.Open(r.p, r.host, "s1", cfg)
	if err != nil {
		return nil, err
	}
	return ps.(*session), nil
}

func (r *rig) mustOpen(cfg provider.SessionConfig) *session {
	r.T.Helper()
	s, err := r.open(cfg)
	if err != nil {
		r.T.Fatal(err)
	}
	return s
}

// params is the params of the n-th message of method the fake read.
func (r *rig) params(method string, n int) map[string]any {
	r.T.Helper()
	reqs := script.Requests(r.T, r.log, method)
	if len(reqs) <= n {
		r.T.Fatalf("%s #%d not sent; methods: %v", method, n, script.Methods(r.T, r.log))
	}
	var p map[string]any
	if err := json.Unmarshal(reqs[n].Params, &p); err != nil {
		r.T.Fatal(err)
	}
	return p
}

// until reads events up to the first of kind, returning all of them.
func until(t *testing.T, s provider.Session, kind provider.EventKind) []provider.Event {
	t.Helper()
	var out []provider.Event
	for {
		ev := providertest.NextEvent(t, s)
		out = append(out, ev)
		if ev.Kind == kind {
			return out
		}
	}
}

func of(evs []provider.Event, kind provider.EventKind) []provider.Event {
	var out []provider.Event
	for _, ev := range evs {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

// askScript is a turn that asks permission for tool-1 and waits.
var askScript = script.Script{Turns: []script.Turn{{Steps: []script.Step{
	{ToolCall: &script.ToolCall{ID: "tool-1", Title: "Edit main.go", Kind: "edit"}},
	{Request: &script.Request{Method: "session/request_permission", Params: json.RawMessage(`{"toolCall":{"toolCallId":"tool-1"},"options":[
		{"optionId":"a1","name":"Allow","kind":"allow_once"},{"optionId":"a2","name":"Always","kind":"allow_always"},{"optionId":"r1","name":"Reject","kind":"reject_once"}]}`)}},
}}}}

// twoAsksScript is a turn that asks permission for tool-1 and tool-2, both
// open at once, and waits for the cancel.
var twoAsksScript = script.Script{Turns: []script.Turn{{Steps: []script.Step{
	{ToolCall: &script.ToolCall{ID: "tool-1", Title: "Edit main.go", Kind: "edit"}},
	{ToolCall: &script.ToolCall{ID: "tool-2", Title: "Edit util.go", Kind: "edit"}},
	{Request: &script.Request{Method: "session/request_permission", NoWait: true, Params: json.RawMessage(`{"toolCall":{"toolCallId":"tool-1"},"options":[
		{"optionId":"a1","name":"Allow","kind":"allow_once"},{"optionId":"r1","name":"Reject","kind":"reject_once"}]}`)}},
	{Request: &script.Request{Method: "session/request_permission", NoWait: true, Params: json.RawMessage(`{"toolCall":{"toolCallId":"tool-2"},"options":[
		{"optionId":"a1","name":"Allow","kind":"allow_once"},{"optionId":"r1","name":"Reject","kind":"reject_once"}]}`)}},
	{WaitCancel: true},
}}}}

// TestContract: ACP sessions keep provider.Session's contract, with two
// requests open at once, each answered by its id.
func TestContract(t *testing.T) {
	providertest.CheckContract(t, providertest.Contract{
		Idle: func(t *testing.T) provider.Session {
			s := newRig(t, script.Script{}).mustOpen(provider.SessionConfig{})
			until(t, s, provider.EvStarted)
			return s
		},
		Asking: func(t *testing.T) (provider.Session, string, string) {
			s := newRig(t, twoAsksScript).mustOpen(provider.SessionConfig{})
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "edit them"}); err != nil {
				t.Fatal(err)
			}
			var ids []string
			for range 2 {
				asked := until(t, s, provider.EvPermissionRequested)
				ids = append(ids, asked[len(asked)-1].ToolUseID)
			}
			return s, ids[0], ids[1]
		},
	})
}

// TestTurnEnd: an ACP turn ends as every provider's does
// (providertest.CheckTurnEnd), through the one end of a turn: its reply
// left open, its tool calls left open failed in the order they started,
// then processing_finished; the late end of a tool call it closed reports
// nothing.
func TestTurnEnd(t *testing.T) {
	providertest.CheckTurnEnd(t, providertest.TurnEnd{
		Open: func(t *testing.T) provider.Session {
			s := newRig(t, script.TurnEnd()).mustOpen(provider.SessionConfig{})
			until(t, s, provider.EvStarted)
			return s
		},
		After: provider.EvUsage,
		Late: func(t *testing.T, s provider.Session) {
			if err := s.(*session).agentServer().Conn.Notify(script.AfterMethod, nil); err != nil {
				t.Fatal(err)
			}
		},
	})
}

// TestTurnEndFailsOpenTool: a tool call still in_progress when the agent
// answers session/prompt ends with the turn: the reply left open handed,
// then tool_finished for the tool, failed, then the turn's end once, with
// the stop reason; for a cancelled turn, its interrupted end.
func TestTurnEndFailsOpenTool(t *testing.T) {
	steps := []script.Step{
		{ToolCall: &script.ToolCall{ID: "tool-1", Title: "Run the tests", Kind: "execute", Status: "in_progress"}},
		{Text: "Running them.", MessageID: "msg-1"},
	}
	for _, tc := range []struct {
		name   string
		turn   script.Turn
		end    provider.EventKind
		reason string
	}{
		{"end_turn", script.Turn{Steps: steps}, provider.EvProcessingFinished, "end_turn"},
		{"max_tokens", script.Turn{Steps: steps, StopReason: "max_tokens"}, provider.EvProcessingFinished, "max_tokens"},
		{"cancelled", script.Turn{Steps: append(slices.Clone(steps), script.Step{WaitCancel: true})}, provider.EvTurnInterrupted, "cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newRig(t, script.Script{Turns: []script.Turn{tc.turn}}).mustOpen(provider.SessionConfig{})
			until(t, s, provider.EvStarted)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "run the tests"}); err != nil {
				t.Fatal(err)
			}
			until(t, s, provider.EvToolStarted)
			if tc.end == provider.EvTurnInterrupted {
				testutil.Eventually(t, "the reply's chunk", 5*time.Second, func() bool {
					s.mapper.mu.Lock()
					defer s.mapper.mu.Unlock()
					return s.mapper.turn.Replies.IsOpen("msg-1")
				})
				if err := s.Cancel(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			evs := until(t, s, tc.end)
			var got []provider.EventKind
			for _, ev := range evs {
				if ev.Kind != provider.EvNotification {
					got = append(got, ev.Kind)
				}
			}
			want := []provider.EventKind{provider.EvResponse, provider.EvToolFinished, tc.end}
			if !slices.Equal(got, want) {
				t.Fatalf("the end %v, want %v: %+v", got, want, evs)
			}
			reply, tool, end := evs[0], evs[1], evs[len(evs)-1]
			if reply.Text != "Running them." || tool.ToolUseID != "tool-1" || tool.Tool != "Run the tests" || tool.Success || end.Reason != tc.reason {
				t.Errorf("reply %q, tool %s %q success %v, end reason %q", reply.Text, tool.ToolUseID, tool.Tool, tool.Success, end.Reason)
			}
			if s.mapper.inTurn() {
				t.Error("the turn is still open")
			}
		})
	}
}

// TestReplies: the replies reach the session once and whole, with and
// without the agent's messageId.
func TestReplies(t *testing.T) {
	for _, ids := range []bool{true, false} {
		t.Run(map[bool]string{true: "message-ids", false: "no-ids"}[ids], func(t *testing.T) {
			providertest.CheckReplies(t, providertest.Replies{
				Open: func(t *testing.T, sc providertest.Script) provider.Session {
					s2, err := script.Replies(sc, ids)
					if err != nil {
						t.Fatal(err)
					}
					s := newRig(t, s2).mustOpen(provider.SessionConfig{})
					until(t, s, provider.EvStarted)
					return s
				},
				Sent: func(t *testing.T, ps provider.Session) string {
					s := ps.(*session)
					testutil.Eventually(t, "the cut reply's chunk", 5*time.Second, func() bool {
						s.mapper.mu.Lock()
						defer s.mapper.mu.Unlock()
						id := s.mapper.ids.cur
						if ids {
							id = "msg-cut-1"
						}
						return s.mapper.turn.Replies.Text(id) == script.CutText
					})
					return script.CutText
				},
				CutDelivers: true,
			})
		})
	}
}

// TestOpen: initialize asks for version 1 offering files and terminals;
// session/new has the folder and KoeCode's MCP server; the session follows
// the ACP session and announces resume.
func TestOpen(t *testing.T) {
	r := newRig(t, script.Script{})
	s := r.mustOpen(provider.SessionConfig{KoeCodeMCP: &provider.MCPServer{Command: "/bin/koecode", Args: []string{"mcp"}, Env: map[string]string{"A": "1"}}})
	started := until(t, s, provider.EvStarted)[0]
	if started.AgentSessionID == "" || started.AgentSessionID != s.AgentSessionID() || started.Source != provider.SourceStartup {
		t.Fatalf("started %+v, session %q", started, s.AgentSessionID())
	}
	init := r.params("initialize", 0)
	caps, _ := json.Marshal(init["clientCapabilities"])
	if init["protocolVersion"] != float64(1) || !strings.Contains(string(caps), `"readTextFile":true`) || !strings.Contains(string(caps), `"terminal":true`) {
		t.Errorf("initialize %v", init)
	}
	nw := r.params("session/new", 0)
	mcp, _ := json.Marshal(nw["mcpServers"])
	if nw["cwd"] != s.Cfg.Cwd || !strings.Contains(string(mcp), `"name":"koecode"`) || !strings.Contains(string(mcp), `"command":"/bin/koecode"`) {
		t.Errorf("session/new %v", nw)
	}
	if _, ok := nw["systemPrompt"]; ok {
		t.Errorf("systemPrompt sent to an agent that does not announce it")
	}
	if got := s.OpenedCapabilities(); !slices.Equal(got, []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAskUserQuestion}) {
		t.Errorf("capabilities %v", got)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.reported) != 1 || r.reported[0] != provider.AgentLoginOK {
		t.Errorf("reported %v", r.reported)
	}
}

// prompts are the prompt blocks of the n-th session/prompt.
func (r *rig) prompts(n int) []string {
	var out []string
	for _, b := range r.params("session/prompt", n)["prompt"].([]any) {
		out = append(out, b.(map[string]any)["text"].(string))
	}
	return out
}

// TestPrompt: the user's text reaches the agent whole in a block of its
// own; the system prompt (first prompt only) and the voice context go in
// the envelope, which neither the live chat nor the history show.
func TestPrompt(t *testing.T) {
	r := newRig(t, script.Script{})
	s := r.mustOpen(provider.SessionConfig{SystemPrompt: "SYSTEM RULES"})
	until(t, s, provider.EvStarted)
	long := "first line\nsecond line\n" + strings.Repeat("x", 5000)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: long, Voice: true, MessageID: "m1"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	providertest.CheckPromptNamed(t, evs, "m1")
	sub := of(evs, provider.EvPromptSubmitted)
	if len(sub) != 1 || sub[0].Text != long || sub[0].MessageID != "m1" || len(of(evs, provider.EvProcessingStarted)) != 1 {
		t.Fatalf("events %+v", evs)
	}
	if rep := of(evs, provider.EvResponse); len(rep) != 1 || !strings.HasPrefix(rep[0].Text, "echo: first line") {
		t.Fatalf("replies %+v", rep)
	}
	blocks := r.prompts(0)
	if len(blocks) != 2 || blocks[0] != long || !strings.HasPrefix(blocks[1], envelopeOpen) || !strings.Contains(blocks[1], "SYSTEM RULES") {
		t.Fatalf("blocks %q", blocks)
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "again", MessageID: "m2"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	if b := r.prompts(1); len(b) > 1 && strings.Contains(b[1], "SYSTEM RULES") {
		t.Errorf("the system prompt went twice: %q", b)
	}
	items, err := s.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var users []string
	for _, it := range items {
		if it.Kind == koewire.ChatItemKindUser {
			users = append(users, it.ID+"="+it.User.Text)
			if strings.Contains(it.User.Text, envelopeOpen) {
				t.Errorf("the envelope shows in the history: %q", it.User.Text)
			}
		}
	}
	if len(users) != 2 || users[0] != "m1="+long || users[1] != "m2=again" {
		t.Errorf("history users %q", users)
	}
}

// TestSystemPromptField: an agent that announces systemPrompt gets it in
// session/new, and the first prompt has no envelope.
func TestSystemPromptField(t *testing.T) {
	r := newRig(t, script.Script{SystemPrompt: true})
	s := r.mustOpen(provider.SessionConfig{SystemPrompt: "SYSTEM RULES"})
	until(t, s, provider.EvStarted)
	sp, _ := json.Marshal(r.params("session/new", 0)["systemPrompt"])
	if !strings.Contains(string(sp), "SYSTEM RULES") {
		t.Errorf("systemPrompt %s", sp)
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	for _, b := range r.prompts(0)[1:] {
		if strings.Contains(b, "SYSTEM RULES") {
			t.Errorf("system prompt in the prompt too")
		}
	}
}

// TestToolCalls: a tool call starts and finishes with its output; a diff
// is a file change; thoughts and the plan are never replies (they are
// EvThought and EvPlan, thread_test.go).
func TestToolCalls(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Thought: "thinking"},
		{Plan: json.RawMessage(`[{"content":"step","priority":"high","status":"pending"}]`)},
		{ToolCall: &script.ToolCall{ID: "t1", Title: "Write a.go", Kind: "edit", Status: "in_progress"}},
		{ToolUpdate: &script.ToolCall{ID: "t1", Status: "completed", Diff: &script.Diff{Path: "{{cwd}}/a.go", NewText: "package a"}}},
		{ToolCall: &script.ToolCall{ID: "t2", Title: "Run", Kind: "execute"}},
		{ToolUpdate: &script.ToolCall{ID: "t2", Status: "failed", Text: "boom"}},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	fin := of(evs, provider.EvToolFinished)
	if len(of(evs, provider.EvToolStarted)) != 2 || len(fin) != 2 || !fin[0].Success || fin[1].Success || !strings.Contains(string(fin[1].Output), "boom") {
		t.Fatalf("tools %+v", evs)
	}
	files := of(evs, provider.EvFilesModified)
	if len(files) != 1 || files[0].Files[0].Path != "a.go" {
		t.Errorf("files %+v", files)
	}
	if len(of(evs, provider.EvResponse)) != 0 {
		t.Errorf("thoughts or plan as replies: %+v", of(evs, provider.EvResponse))
	}
}

// TestCancel: Cancel sends session/cancel, the open permission request is
// answered cancelled and the turn ends as interrupted (the agent's answer
// stopReason cancelled, EvTurnInterrupted), not as a finished turn; with no
// turn it is ErrNoTurn. A plain end of turn would put the session in «Needs
// you».
func TestCancel(t *testing.T) {
	// The agent waits for session/cancel after its request is answered, so
	// its answer is the cancelled one whatever order the two come in.
	steps := append(slices.Clone(askScript.Turns[0].Steps), script.Step{WaitCancel: true})
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: steps}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.Cancel(context.Background()); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("Cancel with no turn: %v", err)
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "edit it"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvTurnInterrupted)
	if end := evs[len(evs)-1]; end.Reason != string(protocol.StopReasonCancelled) {
		t.Errorf("interrupted end %+v", end)
	}
	if len(of(evs, provider.EvProcessingFinished)) != 0 {
		t.Errorf("a finished end too: %v", evs)
	}
	if len(script.Requests(t, r.log, "session/cancel")) != 1 {
		t.Errorf("session/cancel not sent")
	}
	ans := script.Answers(t, r.log, "session/request_permission")
	if len(ans) != 1 || !strings.Contains(string(ans[0].Result), "cancelled") {
		t.Errorf("permission answers %+v", ans)
	}
}

// TestTurnEndOfEachAnswer: only the answer stopReason cancelled ends the
// turn as interrupted; an answer after a cancel the agent came too late
// for (end_turn) and any other answer or a failed call are a finished
// turn.
func TestTurnEndOfEachAnswer(t *testing.T) {
	for _, c := range []struct {
		err    error
		reason protocol.StopReason
		want   provider.EventKind
	}{
		{nil, protocol.StopReasonCancelled, provider.EvTurnInterrupted},
		{nil, protocol.StopReasonEndTurn, provider.EvProcessingFinished},
		{nil, protocol.StopReasonMaxTokens, provider.EvProcessingFinished},
		{nil, protocol.StopReasonRefusal, provider.EvProcessingFinished},
		{errors.New("the connection closed"), "", provider.EvProcessingFinished},
	} {
		if got := turnEnd(c.err, c.reason); got != c.want {
			t.Errorf("turnEnd(%v, %q) = %v, want %v", c.err, c.reason, got, c.want)
		}
	}
}

// TestExit: an agent that ends by itself ends the session with its exit
// status.
func TestExit(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{{Stderr: "dying"}, {Exit: script.Int(3)}}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "die"}); err != nil {
		t.Fatal(err)
	}
	failed := until(t, s, provider.EvFailed)
	ev := failed[len(failed)-1]
	if !strings.Contains(ev.Error.Text, "3") {
		t.Errorf("error %+v", ev.Error)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
}

// TestExitRightAfterTheAnswer: an agent that writes its turn (more tool
// calls than the session's event buffer holds, then its reply) and the
// answer to session/prompt, then exits at once. Nothing reads the
// session's events until its process exited, so the exit is seen while
// its last messages are still being handled. The server's watch acts only
// once all of them were (ServerWatch.Served), and after the answer's turn
// end (serverEnded waits for the call): the turn ends finished with the
// full reply, and the exit is reported after it, with no turn left to fail.
func TestExitRightAfterTheAnswer(t *testing.T) {
	var steps []script.Step
	tools := agentkit.EventBuffer
	for i := range tools {
		id := fmt.Sprintf("t%d", i)
		steps = append(steps, script.Step{ToolCall: &script.ToolCall{ID: id}}, script.Step{ToolUpdate: &script.ToolCall{ID: id, Status: "completed"}})
	}
	const reply = "All of the reply."
	steps = append(steps, script.Step{Text: "All of ", MessageID: "r1"}, script.Step{Text: "the reply.", MessageID: "r1"})
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: steps, ExitAfter: script.Int(0)}}})
	s := r.mustOpen(provider.SessionConfig{})
	srv := s.agentServer()
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "answer and exit"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-srv.Proc.Exited():
	case <-time.After(10 * time.Second):
		t.Fatal("the agent did not exit")
	}
	var got []string
	for {
		ev := providertest.NextEvent(t, s)
		switch ev.Kind {
		case provider.EvResponse:
			if ev.Text != reply {
				t.Errorf("reply %q, want %q", ev.Text, reply)
			}
			got = append(got, "reply")
		case provider.EvToolFinished:
			if !ev.Success {
				got = append(got, "tool failed "+ev.ToolUseID)
			}
		case provider.EvProcessingFinished, provider.EvTurnInterrupted:
			got = append(got, fmt.Sprint(ev.Kind))
		case provider.EvFailed:
			got = append(got, "failed:"+ev.Error.Code)
		}
		if ev.Kind == provider.EvFailed {
			break
		}
	}
	finished := fmt.Sprint(provider.EvProcessingFinished)
	if want := []string{"reply", finished, "failed:" + texts.CodeAgentServerExited}; !slices.Equal(got, want) {
		t.Fatalf("events %q, want %q", got, want)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed")
	}
	select {
	case ev, ok := <-s.Events():
		if ok {
			t.Errorf("after the session ended: %+v", ev)
		}
	default:
	}
}

// TestClear: /clear is a new conversation in the same process.
func TestClear(t *testing.T) {
	r := newRig(t, script.Script{})
	s := r.mustOpen(provider.SessionConfig{})
	old := until(t, s, provider.EvStarted)[0].AgentSessionID
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/clear"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvStarted)
	ended := of(evs, provider.EvEnded)
	started := evs[len(evs)-1]
	if len(ended) != 1 || ended[0].AgentSessionID != old || started.Source != provider.SourceClear || started.AgentSessionID == old || s.AgentSessionID() != started.AgentSessionID {
		t.Fatalf("clear events %+v", evs)
	}
	if len(script.Requests(t, r.log, "session/new")) != 2 || len(script.Requests(t, r.log, "initialize")) != 1 {
		t.Errorf("methods %v", script.Methods(t, r.log))
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/compact"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	if b := r.prompts(0); b[0] != "/compact" {
		t.Errorf("/compact sent as %q", b)
	}
}

// TestOpenErrors: another protocol version and a login the agent needs
// are start errors with their text, reported for the catalogue.
func TestOpenErrors(t *testing.T) {
	for _, c := range []struct {
		name  string
		sc    script.Script
		code  string
		login provider.AgentLogin
	}{
		{"version", script.Script{ProtocolVersion: 2}, "acp_protocol_version", provider.AgentLoginUnknown},
		{"auth", script.Script{AuthRequired: true}, "acp_login_required", provider.AgentLoginRequired},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, c.sc)
			_, err := r.open(provider.SessionConfig{Agent: "grok"})
			var se *provider.StartError
			if c.sc.AuthRequired && errors.As(err, &se) && se.Message.Args["command"] != "grok login" {
				t.Fatalf("unexpected login instructions: %+v", se.Message)
			}
			if errors.Is(err, provider.ErrAgentNotSignedIn) != c.sc.AuthRequired {
				t.Fatalf("unexpected sign-in classification: %v", err)
			}
			if !errors.As(err, &se) || se.Message.Code != c.code {
				t.Fatalf("open: %v (%+v)", err, se)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(r.reported) != 1 || r.reported[0] != c.login || r.lastErr.Code != c.code {
				t.Errorf("reported %v %+v", r.reported, r.lastErr)
			}
		})
	}
}

// TestUnserved: a method the engine does not serve is -32601 at once, and
// the turn goes on.
func TestUnserved(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Request: &script.Request{Method: "elicitation/create", Params: json.RawMessage(`{}`)}},
		{Request: &script.Request{Method: "vendor/whatever", Params: json.RawMessage(`{}`)}},
		{Text: "done"},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	if rep := of(evs, provider.EvResponse); len(rep) != 1 || rep[0].Text != "done" {
		t.Errorf("replies %+v", rep)
	}
	for _, m := range []string{"elicitation/create", "vendor/whatever"} {
		if a := script.Answers(t, r.log, m); len(a) != 1 || a[0].Error == nil || a[0].Error.Code != -32601 {
			t.Errorf("%s answered %+v", m, a)
		}
	}
}

func TestGrokResetsPermissions(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		cfg          provider.SessionConfig
		noResume     bool
	}{
		{"new", "session/new", provider.SessionConfig{}, false},
		{"worker", "session/new", provider.SessionConfig{PlanAgent: &provider.PlanPolicy{}}, false},
		{"resume", "session/resume", provider.SessionConfig{AgentSessionID: "saved"}, false},
		{"load", "session/load", provider.SessionConfig{AgentSessionID: "saved"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, script.Script{NoResume: tc.noResume})
			tc.cfg.Agent = "grok"
			tc.cfg.PermissionMode = provider.PermissionModeAuto
			s := r.mustOpen(tc.cfg)
			until(t, s, provider.EvStarted)
			meta, _ := r.params(tc.method, 0)["_meta"].(map[string]any)
			if meta["autoMode"] != false || meta["yoloMode"] != false {
				t.Fatalf("%s: %v", tc.method, meta)
			}
		})
	}
}

// TestReopen: a saved conversation reopens with session/resume, else
// session/load, else a new one with a status line; every status line has
// the source the chat shows (provider.StatusLineSource).
func TestReopen(t *testing.T) {
	for _, c := range []struct {
		name   string
		sc     script.Script
		method string
		status bool
	}{
		{"resume", script.Script{}, "session/resume", false},
		{"load", script.Script{NoResume: true}, "session/load", false},
		{"none", script.Script{NoResume: true, NoLoad: true}, "session/new", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, c.sc)
			s := r.mustOpen(provider.SessionConfig{})
			id := until(t, s, provider.EvStarted)[0].AgentSessionID
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hello", MessageID: "m1"}); err != nil {
				t.Fatal(err)
			}
			until(t, s, provider.EvProcessingFinished)
			_ = s.Close()
			ps, err := r.Open(r.p, nil, "s2", provider.SessionConfig{Agent: "fake", AgentSessionID: id, Model: "big"})
			if err != nil {
				t.Fatal(err)
			}
			evs := until(t, ps, provider.EvStarted)
			if n := len(script.Requests(t, r.log, c.method)); n == 0 {
				t.Errorf("%s not sent: %v", c.method, script.Methods(t, r.log))
			}
			// The model asked for is not offered: a status line says so.
			evs = append(evs, until(t, ps, provider.EvNotification)...)
			if c.status {
				evs = append(evs, until(t, ps, provider.EvNotification)...)
			}
			var lines []string
			for _, ev := range of(evs, provider.EvNotification) {
				lines = append(lines, ev.Error.Code)
				// Every line reaches the chat (session/live.go).
				if ev.Source != provider.StatusLineSource {
					t.Errorf("status line %s from source %q", ev.Error.Code, ev.Source)
				}
			}
			if c.status && !strings.Contains(strings.Join(lines, ","), "acp_no_resume") {
				t.Errorf("status lines %v", lines)
			}
			caps := ps.(*session).OpenedCapabilities()
			if c.status != !slices.Contains(caps, koewire.ProviderCapabilityResume) || !slices.Contains(caps, koewire.ProviderCapabilityInternalMessages) {
				t.Errorf("capabilities %v", caps)
			}
		})
	}
}

// TestStdoutClosed: the agent's stdout closing while its process runs is
// a lost connection. With a reply open, the reply is handed with what
// came, then agent_server_disconnected naming the agent, then the turn's
// end; the agent is stopped and Done is closed. A new session with the
// saved id then resumes the conversation.
func TestStdoutClosed(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{{Text: "Half", MessageID: "r1"}, {CloseStdout: true}}}}})
	s := r.mustOpen(provider.SessionConfig{})
	id := until(t, s, provider.EvStarted)[0].AgentSessionID
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hello", MessageID: "m1"}); err != nil {
		t.Fatal(err)
	}
	providertest.CheckLostEnd(t, s, "Fake", "Half")
	select {
	case <-s.agentServer().Proc.Exited():
	default:
		t.Fatal("the agent still runs once Done is closed")
	}

	ps, err := r.Open(r.p, nil, "s2", provider.SessionConfig{Agent: "fake", AgentSessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	if ev := until(t, ps, provider.EvStarted)[0]; ev.Source != provider.SourceResume || ev.AgentSessionID != id {
		t.Fatalf("reopened: %+v, want resume of %s", ev, id)
	}
}
