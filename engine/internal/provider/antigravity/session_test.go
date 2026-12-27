// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"context"
	"encoding/json"

	"errors"

	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/hooktest"
)

type editor struct {
	provider.PTY
	done  chan struct{}
	wrote chan string
}

func (p *editor) Done() <-chan struct{}               { return p.done }
func (p *editor) PasteMode() (bool, bool)             { return true, true }
func (p *editor) NotifyOutput(chan<- struct{}) func() { return func() {} }
func (p *editor) WriteWait(ctx context.Context, b []byte) error {
	select {
	case p.wrote <- string(b):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *editor) Canonical() bool { return false }

type replay struct {
	*Session
	h                  *hook
	pty                *editor
	send, report, line func(string)
}

func startReplay(t *testing.T) *replay {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	server := hooktest.StartServer(t)
	cfg := provider.SessionConfig{Cwd: t.TempDir(), StateDir: t.TempDir(), SessionID: "one", GrantTerminalTrust: func(string) error { return nil }}
	open := func() *Session {
		s, err := Start(server, provider.AllowAll{}, tuihooks.LaunchInput{Config: cfg, Executable: "agy"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			s.Close()
			for range s.Events() {
			}
		})
		return s
	}
	s := open()
	cfg.SessionID = "two"
	other := open()
	if _, err := os.Stat(filepath.Join(cfg.Cwd, ".agents")); !os.IsNotExist(err) {
		t.Fatal("modified project")
	}
	dir := filepath.Join(s.root.path, id)
	logs := filepath.Join(dir, ".system_generated", "logs")
	if err = os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(logs, "transcript.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	line := func(l string) {
		if _, err := f.WriteString(l + "\n"); err != nil {
			t.Fatal(err)
		}
		s.log.Flush()
	}
	h := hook{ConversationID: id, RootConversationID: id, Cwd: cfg.Cwd, ArtifactDirectoryPath: dir, TranscriptPath: filepath.Join(logs, "transcript_full.jsonl"), InitialNumSteps: 1, LastUserInput: "hello"}
	send := func(name string) {
		h.HookEventName = name
		if code, _ := hooktest.Post(t, s.Route.URL(), h); code != 200 {
			t.Fatal(code)
		}
	}
	report := func(state string) {
		s.OnProgramStatus(term.ProgramStatus{App: "antigravity", State: state, Kind: "permission"})
	}
	pty := &editor{done: make(chan struct{}), wrote: make(chan string, 4)}
	t.Cleanup(func() { close(pty.done) })
	s.Attach(pty)
	report("idle")
	select {
	case <-s.started:
		t.Fatal("started without status line")
	default:
	}
	if err = s.Route.Side("status", []byte(`{"agent_state":"idle"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.started:
	default:
		t.Fatal("missed editor")
	}

	report("working")
	send("SessionStart")
	send("PreInvocation")
	if !s.Gate.InTurn() || other.Gate.InTurn() || s.AgentSessionID() != id || other.AgentSessionID() != "" {
		t.Fatal("route isolation")
	}
	return &replay{s, &h, pty, send, report, line}
}
func TestAgyLateReply(t *testing.T) {
	r := startReplay(t)
	s, h, send, report, line := r.Session, r.h, r.send, r.report, r.line
	h.FullyIdle = true
	h.TerminationReason = "NO_TOOL_CALL"
	send("Stop")
	if !s.Gate.InTurn() {
		t.Fatal("closed on Stop")
	}
	report("done")
	if !s.Gate.InTurn() {
		t.Fatal("closed before reply")
	}
	line(`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","content":"OK","model":"test","input_tokens":10,"output_tokens":2}`)
	if s.Gate.InTurn() {
		t.Fatal("missed late reply")
	}
}
func TestAgyParallel(t *testing.T) {
	r := startReplay(t)
	s, h, send, report, line := r.Session, r.h, r.send, r.report, r.line
	var err error
	line(`{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command"},{"name":"run_command"}]}`)
	h.ToolCall.ID = "call"
	h.ToolCall.Name = "run_command"
	h.StepIdx = 4
	send("PreToolUse")
	report("blocked")
	if err = s.Route.Side("status", []byte(`{"agent_state":"waiting","conversation_id":"`+id+`","tool_confirmation_pending":true}`)); err != nil {
		t.Fatal(err)
	}
	if err = s.AnswerPermission(t.Context(), provider.PermissionAnswer{Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatal(err)
	}
	line(`{"step_index":4,"type":"GENERIC","status":"CANCELED"}`)
	if !s.Gate.InTurn() {
		t.Fatal("canceled before idle")
	}
	report("idle")
	if s.Gate.InTurn() {
		t.Fatal("cancellation without Stop")
	}

}
func pending(t *testing.T) *replay {
	r := startReplay(t)
	s, h, send, report, line := r.Session, r.h, r.send, r.report, r.line
	var err error
	h.StepIdx = 7
	h.ToolCall.ID = "single"
	h.ToolCall.Name = "run_command"

	line(`{"step_index":6,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command"}]}`)
	send("PreToolUse")
	if err = s.Route.Side("status", []byte(`{"conversation_id":"`+id+`","tool_confirmation_pending":true}`)); err != nil {
		t.Fatal(err)
	}
	report("blocked")
	return r
}
func TestAgyPermission(t *testing.T) {
	r := pending(t)
	s, pty, report, send := r.Session, r.pty, r.report, r.send
	confirmed, err := s.press(t.Context(), provider.PermissionAnswer{Granted: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-pty.wrote; got != "1" {
		t.Fatal(got)
	}
	report("working")
	select {
	case <-confirmed:
		t.Fatal("working did not prove execution")
	default:
	}
	send("PostToolUse")
	select {
	case ok := <-confirmed:
		if !ok {
			t.Fatal("unconfirmed")
		}
	default:
		t.Fatal("missing confirmation")
	}
}

func TestAgyStopAfterTools(t *testing.T) {
	r := startReplay(t)
	r.line(`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command"}]}`)
	r.h.FullyIdle = true
	r.h.TerminationReason = "MAX_STEPS"
	r.send("Stop")
	if !r.Gate.InTurn() {
		t.Fatal("closed before OSC")
	}
	r.report("idle")
	if r.Gate.InTurn() {
		t.Fatal("still busy after step limit")
	}
}

func TestAgySwitchDuringLateReply(t *testing.T) {
	r := startReplay(t)
	r.h.FullyIdle = true
	r.h.TerminationReason = "NO_TOOL_CALL"
	r.send("Stop")
	r.report("idle")
	const next = "20000000-0000-4000-8000-000000000002"
	r.h.RootConversationID = next
	r.h.ConversationID = next
	r.h.HookEventName = "PreInvocation"
	dir := filepath.Join(r.root.path, next)
	logs := filepath.Join(dir, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	r.h.ArtifactDirectoryPath = dir
	r.h.TranscriptPath = filepath.Join(logs, "transcript_full.jsonl")
	path := filepath.Join(logs, "transcript.jsonl")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.status("", []byte(`{"agent_state":"idle"}`)) }()
	r.send("PreInvocation")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !r.Gate.InTurn() || r.AgentSessionID() != next || r.Current != next || r.log.Path() != path {
		t.Fatal("failed to switch transcripts")
	}
}

// A status callback must never inspect the watcher owned by delivery.
// Republish the same watcher so both schedules have identical semantics.
func TestAgyStatusDuringLogPublication(t *testing.T) {
	r := startReplay(t)
	r.h.FullyIdle = true
	r.h.TerminationReason = "NO_TOOL_CALL"
	r.send("Stop")
	r.report("done")
	w := r.log
	done := make(chan error, 1)
	go func() { done <- r.status("", []byte(`{"agent_state":"idle"}`)) }()
	r.delivery.Lock()
	r.log = w
	r.delivery.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !r.Gate.InTurn() {
		t.Fatal("lost late reply")
	}
}

func TestAgyEscape(t *testing.T) {
	r := pending(t)
	if _, err := r.press(t.Context(), provider.PermissionAnswer{Always: true}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Fatal(err)
	}
	confirmed, err := r.press(t.Context(), provider.PermissionAnswer{})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-r.pty.wrote; got != "\x1b" {
		t.Fatal(got)
	}
	r.line(`{"step_index":7,"type":"GENERIC","status":"CANCELED"}`)
	select {
	case <-confirmed:
		t.Fatal("confirmed before idle")
	default:
	}
	r.report("idle")
	select {
	case granted, ok := <-confirmed:
		if !ok || granted {
			t.Fatal("wrong outcome")
		}
	default:
		t.Fatal("missing rejection")
	}
	if r.Gate.InTurn() || r.Requests.Prompting() {
		t.Fatal("still pending")
	}
}

func TestAgyChildStop(t *testing.T) {
	r := startReplay(t)
	r.h.ConversationID = "30000000-0000-4000-8000-000000000003"
	r.h.FullyIdle = true
	r.h.TerminationReason = "MAX_STEPS"
	r.send("Stop")
	r.report("idle")
	if !r.Gate.InTurn() || r.AgentSessionID() != id {
		t.Fatal("child closed root")
	}
	r.h.ConversationID = id
	r.send("Stop")
	if !r.Gate.InTurn() {
		t.Fatal("used earlier idle")
	}
	r.report("done")
	if r.Gate.InTurn() {
		t.Fatal("root did not close")
	}
}

// SendInTurn checks Done when it begins waiting on the parked message.
type parkedContext struct {
	context.Context
	once   sync.Once
	parked chan struct{}
}

func (c *parkedContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.parked) })
	return c.Context.Done()
}
func TestAgyInTurn(t *testing.T) {
	r := startReplay(t)
	ctx := &parkedContext{Context: t.Context(), parked: make(chan struct{})}
	sent := make(chan error, 1)
	go func() { sent <- r.SendInTurn(ctx, provider.Prompt{Text: "mid-turn note"}, func() error { return nil }) }()
	select {
	case <-ctx.parked:
	case err := <-sent:
		t.Fatal("message was not parked", err)
	}
	r.h.HookEventName = "PreInvocation"
	r.h.InvocationNum = 1
	for i, conv := range []string{"30000000-0000-4000-8000-000000000003", id, id} {
		r.h.ConversationID = conv
		code, b := hooktest.Post(t, r.Route.URL(), r.h)
		var reply struct{ SystemMessage string }
		if code != 200 || json.Unmarshal(b, &reply) != nil || strings.Contains(reply.SystemMessage, "mid-turn note") != (i == 1) {
			t.Fatalf("invocation %d: %s", i, b)
		}
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if !r.Gate.InTurn() {
		t.Fatal("closed on invocation")
	}
}
