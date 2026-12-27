// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/termtest"
)

// testProfile is a profile with no agent's values but keys for its
// answers in the terminal: allow «y», deny «n».
func testProfile() *Profile {
	return &Profile{
		App:            "test-agent",
		AtRest:         []string{term.StatusIdle},
		Hooks:          HookInstall{Option: "--hooks", Dir: "test-hooks"},
		UnpairedPrefix: "test-request-",
		Keys: TerminalKeys{Permission: func(a provider.PermissionAnswer, _, _ bool) (string, []string, error) {
			if a.Granted {
				return "y", nil, nil
			}
			return "n", nil, nil
		}},
	}
}

// drain collects the session's events until its queue closes.
func drain(s *Session) <-chan []provider.Event {
	out := make(chan []provider.Event, 1)
	go func() {
		var evs []provider.Event
		for ev := range s.Events() {
			evs = append(evs, ev)
		}
		out <- evs
	}()
	return out
}

// A session built from a profile alone, with no extension: its hooks give
// the shared events, a permission request opens paired with its call and
// is answered with the profile's keys, a Stop ends the turn, the channels
// the agent has none of answer ErrNoChannel, and Close removes its hook
// file and ends its events.
func TestSessionFromAProfile(t *testing.T) {
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}
	p := testProfile()
	s := NewSession(p, cfg, SessionOptions{Keyboard: NewKeyboard(fastTyping(), nil)})
	route, err := startTestServer(t).Register(p.Route(HookRouteConfig{SessionID: "S", AgentSessionID: "a", Sink: s.OnHook}))
	if err != nil {
		t.Fatal(err)
	}
	s.Route = route
	file, err := p.Hooks.Write(cfg.StateDir, cfg.SessionID, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	pty := &termtest.FakePTY{}
	s.Attach(pty)
	evs := drain(s)

	in := json.RawMessage(`{"command":"ls"}`)
	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: "p1"})
	s.OnHook(HookEvent{HookEventName: "PreToolUse", SessionID: "a", ToolName: "Bash", ToolUseID: "t1", ToolInput: in, PromptID: "p1"})
	s.OnHook(HookEvent{HookEventName: "PermissionRequest", SessionID: "a", ToolName: "Bash", ToolInput: in, PromptID: "p1"})
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "t1", Granted: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "t1", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("a second answer: %v", err)
	}
	s.OnHook(HookEvent{HookEventName: "PostToolUse", SessionID: "a", ToolName: "Bash", ToolUseID: "t1", ToolInput: in, PromptID: "p1"})
	s.OnHook(HookEvent{HookEventName: "Stop", SessionID: "a", PromptID: "p1", LastAssistantMessage: "listo"})
	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "tarde", PromptID: "p1"})

	if !s.Turns.HasEnded("p1") {
		t.Error("the Stop did not end its turn")
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "x"}); !errors.Is(err, ErrNoChannel) {
		t.Errorf("SendPrompt with no extension: %v", err)
	}
	if err := s.Cancel(context.Background()); !errors.Is(err, ErrNoChannel) {
		t.Errorf("Cancel with no extension: %v", err)
	}
	if err := s.AnswerQuestion(context.Background(), provider.QuestionAnswer{ToolUseID: "t1"}); !errors.Is(err, ErrNoChannel) {
		t.Errorf("AnswerQuestion with no keys: %v", err)
	}
	if writes, _, _ := pty.Typed(); len(writes) != 1 || writes[0] != "y" {
		t.Errorf("typed %q, want the profile's allow key once", writes)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the hook file is still there: %v", err)
	}

	var got []provider.EventKind
	var requested provider.Event
	select {
	case all := <-evs:
		for _, e := range all {
			got = append(got, e.Kind)
			if e.Kind == provider.EvPermissionRequested {
				requested = e
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the events did not end with Close")
	}
	want := []provider.EventKind{
		provider.EvProcessingStarted, provider.EvPromptSubmitted, provider.EvToolStarted, provider.EvPermissionRequested,
		provider.EvToolFinished, provider.EvResponse, provider.EvProcessingFinished, 0,
	}
	if len(got) != len(want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events %v, want %v", got, want)
		}
	}
	if requested.ToolUseID != "t1" || requested.ToolCallID != "t1" {
		t.Errorf("the request is not paired with its call: %+v", requested)
	}
}

// startTestServer is a hook server closed with the test.
func startTestServer(t *testing.T) *HookServer {
	t.Helper()
	server, err := StartHookServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	return server
}

// Start registers the route, writes the hook file the agent composes for
// the route's URL where the profile installs it, and launches with its
// path and the session's configuration; a step that fails leaves no route
// registered and no command.
func TestSessionStart(t *testing.T) {
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir(), Cwd: t.TempDir()}
	p := testProfile()
	var got LaunchInput
	p.Launch = func(in LaunchInput) (term.Spec, error) {
		got = in
		return term.Spec{Path: "agent", Args: []string{p.Hooks.Option, in.HookFile}, Label: in.Config.SessionID}, nil
	}
	server := startTestServer(t)
	s := NewSession(p, cfg, SessionOptions{})
	var url string
	hooks := func(u string) ([]byte, error) { url = u; return []byte(`{"hooks":{}}`), nil }
	if err := s.Start(server, "a", nil, hooks, LaunchInput{New: "a", Executable: "agent"}); err != nil {
		t.Fatal(err)
	}
	if s.Route == nil || s.Route.URL() != url || s.AgentSessionID() != "a" {
		t.Fatalf("route %v, url %q", s.Route, url)
	}
	want := p.Hooks.Path(cfg.StateDir, cfg.SessionID)
	if data, err := os.ReadFile(want); err != nil || string(data) != `{"hooks":{}}` {
		t.Fatalf("hook file %q: %v", data, err)
	}
	if got.HookFile != want || got.Config.SessionID != "S" || got.New != "a" || got.Executable != "agent" {
		t.Fatalf("launch input %+v", got)
	}
	if l := s.Launch(); l.Terminal != provider.TerminalAlways || l.Command.Label != "S" || l.Command.ProgramStatus == nil {
		t.Fatalf("launch %+v", l)
	}

	failed := NewSession(p, provider.SessionConfig{SessionID: "F", StateDir: cfg.StateDir}, SessionOptions{})
	var failedURL string
	err := failed.Start(server, "b", nil, func(u string) ([]byte, error) { failedURL = u; return nil, errors.New("no") }, LaunchInput{})
	if err == nil || failed.Route != nil {
		t.Fatalf("a hook file that cannot be composed: %v, route %v", err, failed.Route)
	}
	if resp, err := http.Post(failedURL, "application/json", strings.NewReader(`{"session_id":"b","hook_event_name":"Stop"}`)); err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("the failed session's route still answers: %v %v", resp, err)
	}

	// A launch that fails leaves no hook file, and the session's events
	// end: it never runs.
	p.Launch = func(LaunchInput) (term.Spec, error) { return term.Spec{}, errors.New("no CLI") }
	unlaunched := NewSession(p, provider.SessionConfig{SessionID: "L", StateDir: cfg.StateDir}, SessionOptions{})
	if err := unlaunched.Start(server, "c", nil, hooks, LaunchInput{}); err == nil {
		t.Fatal("a launch that fails started")
	}
	if _, err := os.Stat(p.Hooks.Path(cfg.StateDir, "L")); !os.IsNotExist(err) {
		t.Errorf("the hook file of a launch that failed is there: %v", err)
	}
	select {
	case _, open := <-unlaunched.Events():
		if open {
			t.Error("an event of a session that never ran")
		}
	case <-time.After(5 * time.Second):
		t.Error("the events of a session that never ran did not end")
	}
}

// A session of an agent that names its requests by id (PairByCallID), on
// the hook bodies Qwen Code 0.29.9 sent (requests_test.go): its calls are
// known by the model's id (tool_call_id) in every event, not by the CLI's
// own tool_use_id; its PermissionRequest hook opens nothing, the request
// its other channel names does (PermissionAsked); the call's PostToolUse
// closes it, and so does the PostToolBatch of a refused call. A request
// closed so is no longer the one an answer is for: the keys never go to
// the next one, which the agent shows instead.
func TestSessionPairsByID(t *testing.T) {
	p := testProfile()
	p.Requests = PairByCallID
	s := NewSession(p, provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}, SessionOptions{Keyboard: NewKeyboard(fastTyping(), nil)})
	route, err := startTestServer(t).Register(p.Route(HookRouteConfig{SessionID: "S", Sink: s.OnHook}))
	if err != nil {
		t.Fatal(err)
	}
	s.Route = route
	pty := &termtest.FakePTY{}
	s.Attach(pty)
	evs := drain(s)

	// A second and a third call of the same turn, with ids of their own.
	call := func(body, id string) string {
		body = strings.ReplaceAll(body, "call_1_0", id)
		return strings.ReplaceAll(body, "8d2e5a77-1b0c-4f3e-a6d9-5c4b3a2f1e00", "cli-"+id)
	}
	s.OnHook(parsedHook(t, `{"session_id":"a","hook_event_name":"UserPromptSubmit","prompt":"hola","prompt_id":"a########0"}`))
	s.OnHook(parsedHook(t, recordedPreToolUse))
	s.OnHook(parsedHook(t, `{"session_id":"a","hook_event_name":"PermissionRequest","prompt_id":"a########0","tool_name":"run_shell_command","tool_input":{"command":"touch koe-marker.txt","description":"Create the marker file."}}`))
	s.PermissionAsked("call_1_0", recordedRequestID, true)
	s.OnHook(parsedHook(t, recordedPostToolUse))

	s.OnHook(parsedHook(t, call(recordedPreToolUse, "call_2_0")))
	s.PermissionAsked("call_2_0", "r2", false)
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "call_1_0", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("an answer to the request its call closed: %v", err)
	}
	// Qwen Code's PostToolBatch repeats the model's id in tool_use_id: by
	// content it would close the call as well, but by id it is read from
	// tool_call_id.
	s.OnHook(parsedHook(t, call(recordedPostToolBatchRefused, "call_2_0")))
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("an answer with no request open: %v", err)
	}

	s.OnHook(parsedHook(t, call(recordedPreToolUse, "call_3_0")))
	s.PermissionAsked("call_3_0", "r3", false)
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "call_3_0", Granted: true}); err != nil {
		t.Fatal(err)
	}
	s.OnHook(parsedHook(t, call(recordedPostToolUse, "call_3_0")))
	if writes, _, _ := pty.Typed(); len(writes) != 1 || writes[0] != "y" {
		t.Errorf("typed %q, want the allow key once, for the third call", writes)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	var got []string
	select {
	case all := <-evs:
		for _, e := range all {
			switch e.Kind {
			case provider.EvToolStarted, provider.EvToolFinished:
				got = append(got, fmt.Sprintf("tool %s", e.ToolUseID))
			case provider.EvPermissionRequested:
				got = append(got, fmt.Sprintf("asked %s %s %s %v", e.ToolUseID, e.ToolCallID, e.Tool, e.AllowAlways))
			case provider.EvPermissionResolved:
				got = append(got, fmt.Sprintf("resolved %s %v", e.ToolUseID, e.Resolution))
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the events did not end with Close")
	}
	want := []string{
		"tool call_1_0", "asked call_1_0 call_1_0 run_shell_command true",
		fmt.Sprintf("resolved call_1_0 %v", provider.PermissionGranted), "tool call_1_0",
		"tool call_2_0", "asked call_2_0 call_2_0 run_shell_command false",
		fmt.Sprintf("resolved call_2_0 %v", provider.PermissionClosed),
		"tool call_3_0", "asked call_3_0 call_3_0 run_shell_command false", "tool call_3_0",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The core takes what the agent's reports say of its requests: working
// after blocked closes the request shown, granted, only for a profile
// whose requests close so (WentOnGrants). An end of the turn with no Stop
// (TurnInterrupted) ends its prompt_id and closes the requests it showed,
// the one shown denied when refused.
func TestSessionProgramStatusAndInterruptedTurn(t *testing.T) {
	for _, grants := range []bool{true, false} {
		p := testProfile()
		p.WentOnGrants = grants
		s := NewSession(p, provider.SessionConfig{SessionID: "S"}, SessionOptions{})
		route, err := startTestServer(t).Register(p.Route(HookRouteConfig{SessionID: "S", AgentSessionID: "a", Sink: s.OnHook}))
		if err != nil {
			t.Fatal(err)
		}
		s.Route = route
		evs := drain(s)
		in := json.RawMessage(`{"command":"ls"}`)
		ask := func(id string) {
			s.OnHook(HookEvent{HookEventName: "PreToolUse", SessionID: "a", ToolName: "Bash", ToolUseID: id, ToolInput: in, PromptID: "p1"})
			s.OnHook(HookEvent{HookEventName: "PermissionRequest", SessionID: "a", ToolName: "Bash", ToolInput: in, PromptID: "p1"})
		}
		s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: "p1"})
		ask("t1")
		s.OnProgramStatus(term.ProgramStatus{State: term.StatusBlocked, Kind: "permission", App: "test-agent"})
		s.OnProgramStatus(term.ProgramStatus{State: term.StatusWorking, App: "test-agent"})
		s.OnProgramStatus(term.ProgramStatus{State: term.StatusWorking, App: "another-app"})
		ask("t2")
		s.TurnInterrupted("p1", true, nil)
		if !s.Turns.HasEnded("p1") {
			t.Error("the interrupted turn did not end")
		}
		s.Close()

		var got []string
		for _, e := range <-evs {
			if e.Kind == provider.EvPermissionResolved {
				got = append(got, fmt.Sprintf("%s %v", e.ToolUseID, e.Resolution))
			}
		}
		want := []string{fmt.Sprintf("t1 %v", provider.PermissionGranted), fmt.Sprintf("t2 %v", provider.PermissionDenied)}
		if !grants {
			// t1 is still open behind t2: t1 is the one shown, so the
			// refusal is t1's.
			want = []string{fmt.Sprintf("t1 %v", provider.PermissionDenied), fmt.Sprintf("t2 %v", provider.PermissionClosed)}
		}
		if !slices.Equal(got, want) {
			t.Errorf("WentOnGrants %v: resolved %v, want %v", grants, got, want)
		}
	}
}

// A question of the profile's own question tool opens as a request of
// that call and is answered with the profile's question keys; an answer
// to a request that is not a question is refused, and the question stays
// open until its call ends.
func TestSessionAnswersQuestionWithKeys(t *testing.T) {
	p := testProfile()
	p.Answers.QuestionTool = "Ask"
	p.Keys.Question = func(a provider.QuestionAnswer) (string, []string, error) {
		return "2", nil, nil
	}
	s := NewSession(p, provider.SessionConfig{SessionID: "S"}, SessionOptions{Keyboard: NewKeyboard(fastTyping(), nil)})
	pty := &termtest.FakePTY{}
	s.Attach(pty)
	evs := drain(s)

	ask := json.RawMessage(`{"questions":[{"question":"¿Cuál?","options":[{"label":"a"},{"label":"b"}]}]}`)
	ls := json.RawMessage(`{"command":"ls"}`)
	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: "p1"})
	s.OnHook(HookEvent{HookEventName: "PreToolUse", SessionID: "a", ToolName: "Bash", ToolUseID: "t1", ToolInput: ls, PromptID: "p1"})
	s.OnHook(HookEvent{HookEventName: "PermissionRequest", SessionID: "a", ToolName: "Bash", ToolInput: ls, PromptID: "p1"})
	if err := s.AnswerQuestion(context.Background(), provider.QuestionAnswer{ToolUseID: "t1"}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Fatalf("a question's answer to a permission: %v", err)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "t1", Granted: true}); err != nil {
		t.Fatal(err)
	}
	s.OnHook(HookEvent{HookEventName: "PostToolUse", SessionID: "a", ToolName: "Bash", ToolUseID: "t1", ToolInput: ls, PromptID: "p1"})
	s.OnHook(HookEvent{HookEventName: "PreToolUse", SessionID: "a", ToolName: "Ask", ToolUseID: "t2", ToolInput: ask, PromptID: "p1"})
	s.OnHook(HookEvent{HookEventName: "PermissionRequest", SessionID: "a", ToolName: "Ask", ToolInput: ask, PromptID: "p1"})
	if err := s.AnswerQuestion(context.Background(), provider.QuestionAnswer{ToolUseID: "t2"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Requests.Answering("t2"); err != nil {
		t.Fatalf("the question closed before its call ended: %v", err)
	}
	s.OnHook(HookEvent{HookEventName: "PostToolUse", SessionID: "a", ToolName: "Ask", ToolUseID: "t2", ToolInput: ask, PromptID: "p1"})
	if err := s.AnswerQuestion(context.Background(), provider.QuestionAnswer{ToolUseID: "t2"}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("an answer after the call ended: %v", err)
	}
	if writes, _, _ := pty.Typed(); strings.Join(writes, "|") != "y|2" {
		t.Errorf("typed %q, want the allow key and then the question's", writes)
	}
	s.Queue.Close()
	select {
	case <-evs:
	case <-time.After(5 * time.Second):
		t.Fatal("the events did not end with Close")
	}
}
