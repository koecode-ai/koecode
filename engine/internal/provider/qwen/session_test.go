// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/testutil/termtest"
	"koecode.ai/engine/internal/wire/koewire"
	koewiretexts "koecode.ai/engine/internal/wire/koewire/texts"
)

// noReports keeps every line of a recording but its OSC reports.
func noReports(l recordings.Line) bool { return l.Kind != recordings.KindReport }

// Every recording replays through the session with the engine reaching
// the CLI only as the profile says: its input lines are written to the
// input file, in order, and nothing else; the only key it presses is one
// Ctrl+C, in the recordings where the engine cancels. Only the late
// answer, which the terminal answered first, is refused
// (provider.ErrNotPending). The engine writes nothing in ~/.qwen.
func TestSessionRecordings(t *testing.T) {
	home := t.TempDir()
	testutil.SetHome(t, home)
	for _, name := range recordings.Names() {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, Options{})
			rec := r.replay(name, nil)
			for _, in := range r.inputs {
				if in.err != nil && !(name == "permission_late" && errors.Is(in.err, provider.ErrNotPending)) {
					t.Errorf("input %s: %v", in.line, in.err)
				}
			}
			r.checkInputs()
			cancels := 0
			for _, l := range rec.Lines {
				if l.Kind == recordings.KindKeys && l.Action == recordings.ActionCancel {
					cancels++
				}
			}
			for _, w := range r.typed() {
				if w != cancelKey {
					t.Errorf("typed %q into the terminal", w)
				}
			}
			if got := len(r.typed()); got != cancels {
				t.Errorf("%d keys typed, want %d (one Ctrl+C per cancel)", got, cancels)
			}
			r.events()
		})
	}
	if _, err := os.Stat(filepath.Join(home, ".qwen")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("~/.qwen: %v, want nothing written there", err)
	}
}

// A prompt's turn starts at its UserPromptSubmit and ends at its Stop; its
// reply and usage come from the dual output's assistant line, once.
func TestSessionText(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("text", nil)
	r.checkInputs()
	sums := summaries(r.events())
	want := []string{"processing_started", "prompt [text] Say hello.",
		"response Hello from the scripted model. This answer streams in pieces.", "processing_finished"}
	var got []string
	for _, s := range sums {
		for _, w := range want {
			if s == w {
				got = append(got, s)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("turn %q, want %q (all: %q)", got, want, sums)
	}
	if count(sums, "usage 1200/30") != 1 {
		t.Fatalf("usage %q, want one", sums)
	}
}

// When Stop comes before the dual output's assistant line, Stop's
// last_assistant_message is the reply, before the turn's end, and the line
// does not repeat it. A deferred tool's request names the tool itself.
func TestSessionFinalReplyOnce(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("mcp", nil)
	r.checkInputs()
	sums := summaries(r.events())
	if n := count(sums, "response Done."); n != 1 {
		t.Fatalf("%d replies «Done.», want 1: %q", n, sums)
	}
	if index(sums, "response Done.") > index(sums, "processing_finished") {
		t.Fatalf("the reply after the turn's end: %q", sums)
	}
	if count(sums, "permission_requested mcp__koecode__list_tasks call_2_0") != 1 {
		t.Fatalf("no request of the deferred tool by its name: %q", sums)
	}
}

// A request opens at control_request, by the model's call id (PreToolUse's
// tool_call_id, never its tool_use_id), and the engine's answer goes on
// the input file and closes it with no report. OSC done and idle_prompt in
// the middle of the turn end nothing: its Stop does.
func TestSessionPermissionAllowed(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("permission", nil)
	r.checkInputs()
	sums := summaries(r.events())
	if count(sums, "permission_requested run_shell_command call_1_0") != 1 || count(sums, "permission_resolved") != 0 {
		t.Fatalf("requests %q: want call_1_0 asked once, closed by the engine's answer", sums)
	}
	if count(sums, "turn_interrupted") != 0 || count(sums, "processing_finished") != 1 ||
		index(sums, "processing_finished") < index(sums, "tool_finished run_shell_command call_1_0 true") {
		t.Fatalf("turn's end %q: want its Stop alone, after the call", sums)
	}
}

// A refusal from the input file ends the turn at the refused
// control_response, with no Stop; then the session takes a prompt.
func TestSessionPermissionRefused(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("permission_refused", nil)
	r.checkInputs()
	if err := r.s.SendPrompt(context.Background(), provider.Prompt{Text: "next", NewTurn: true}); err != nil {
		t.Fatalf("a prompt after the refused turn: %v", err)
	}
	sums := summaries(r.events())
	if count(sums, "turn_interrupted") != 1 || count(sums, "processing_finished") != 0 || count(sums, "permission_resolved") != 0 {
		t.Fatalf("events %q: want the turn interrupted once, the request closed by the engine's answer", sums)
	}
}

// A request answered in the terminal closes at its control_response,
// granted; one refused there is denied, and the turn ends.
func TestSessionPermissionTerminal(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("permission_terminal", nil)
	sums := summaries(r.events())
	if count(sums, "permission_resolved call_1_0 granted") != 1 || count(sums, "processing_finished") != 1 {
		t.Fatalf("events %q: want call_1_0 granted by the terminal, then the Stop", sums)
	}

	r = newRig(t, Options{})
	refused := strings.NewReplacer(`"allowed":true`, `"allowed":false`)
	r.replay("permission_terminal", func(l recordings.Line) bool {
		if l.Kind == recordings.KindStream && strings.Contains(string(l.Data), lineControlResponse) {
			l.Data = json.RawMessage(refused.Replace(string(l.Data)))
			r.stream(strings.ReplaceAll(string(l.Data), recordings.Session, r.s.AgentSessionID()))
			return false
		}
		// The refused turn has no call, no Stop.
		return l.Kind != recordings.KindHook || (l.Hook != "PostToolUse" && l.Hook != "Stop")
	})
	sums = summaries(r.events())
	if count(sums, "permission_resolved call_1_0 denied") != 1 || count(sums, "turn_interrupted") != 1 {
		t.Fatalf("events %q: want call_1_0 denied by the terminal and the turn interrupted", sums)
	}
}

// An answer to a request the terminal answered first is
// provider.ErrNotPending and writes nothing.
func TestSessionPermissionLate(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("permission_late", nil)
	if len(r.inputs) != 2 || r.inputs[0].err != nil || !errors.Is(r.inputs[1].err, provider.ErrNotPending) {
		t.Fatalf("inputs %+v: want the submit, then the late answer refused", r.inputs)
	}
	r.checkInputs()
	if got := len(r.inputFile()); got != 1 {
		t.Fatalf("%d lines in the input file, want the submit alone", got)
	}
	if sums := summaries(r.events()); count(sums, "permission_resolved call_1_0 granted") != 1 {
		t.Fatalf("events %q: want call_1_0 granted by the terminal", sums)
	}
}

// The engine's cancel is one Ctrl+C, and the turn ends at OSC idle, or,
// with no reports, at the first idle_prompt after it; the reply cut is
// still given. A Ctrl+C typed in the terminal ends it at OSC idle; with no
// reports it is not seen (the documented limit).
func TestSessionCancel(t *testing.T) {
	for _, c := range []struct {
		name   string
		keep   func(recordings.Line) bool
		ctrlC  int
		interr int
	}{
		{"engine", nil, 1, 1},
		{"engine, no reports", noReports, 1, 1},
		{"terminal", func(l recordings.Line) bool { return l.Kind != recordings.KindKeys }, 0, 1},
		{"terminal, no reports", func(l recordings.Line) bool { return l.Kind != recordings.KindKeys && noReports(l) }, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, Options{})
			r.replay("cancel", c.keep)
			if got := len(r.typed()); got != c.ctrlC {
				t.Fatalf("%d keys typed %q, want %d", got, r.typed(), c.ctrlC)
			}
			sums := summaries(r.events())
			if count(sums, "turn_interrupted") != c.interr || count(sums, "processing_finished") != 0 {
				t.Fatalf("events %q: want %d interrupted end, no finished one", sums, c.interr)
			}
			if count(sums, "response Line 1 of a long answer.") != 1 {
				t.Fatalf("events %q: want the cut reply", sums)
			}
		})
	}
}

// A failed turn ends at StopFailure, with its error.
func TestSessionFailed(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("failed", nil)
	if sums := summaries(r.events()); count(sums, "processing_finished failure=invalid_request") != 1 {
		t.Fatalf("events %q: want the turn failed (invalid_request)", sums)
	}
}

// /clear, sent on the input file, restarts the conversation in place: its
// SessionEnd clear and SessionStart clear, then the next turn, with no new
// session_start on the dual output.
func TestSessionClear(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("clear", nil)
	r.checkInputs()
	sums := summaries(r.events())
	end, start := index(sums, "ended clear restart=true"), index(sums, "started clear")
	if end < 0 || start < end || count(sums, "processing_finished") != 2 || count(sums, "processing_started") != 2 {
		t.Fatalf("events %q: want a turn, the restart in place, another turn", sums)
	}
	if count(sums, "processing_started") != 2 || index(sums, "processing_started") > end {
		t.Fatalf("events %q", sums)
	}
}

// A background subagent's task-notification opens a turn with no
// UserPromptSubmit: it starts at the dual output's user line (reported as
// a background turn) and ends at its Stop. The subagent's own call that
// needs permission opens no request.
func TestSessionSubagentTurn(t *testing.T) {
	r := newRig(t, Options{})
	r.replay("subagent", nil)
	sums := summaries(r.events())
	bg := index(sums, "background_turn <task-notification>")
	first := index(sums, "processing_finished")
	if bg < 0 || bg < first || count(sums, "background_turn") != 1 || count(sums, "processing_finished") != 2 {
		t.Fatalf("events %q: want the main turn, then the notification's turn", sums)
	}
	if sums[bg+1] != "processing_started" {
		t.Fatalf("events %q: the background turn's start", sums)
	}
	if n := count(sums, "permission_requested"); n != 1 {
		t.Fatalf("events %q: want the agent tool's request alone", sums)
	}
}

// userLine is a main-thread user line of the dual output with text.
func userLine(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "parent_tool_use_id": nil,
		"message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}}}})
	return string(b)
}

// assistantLine is a main-thread assistant line with text.
func assistantLine(id, text string) string {
	b, _ := json.Marshal(map[string]any{"type": "assistant", "parent_tool_use_id": nil,
		"message": map[string]any{"id": id, "role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}})
	return string(b)
}

// A prompt typed in the terminal opens one turn, at its UserPromptSubmit,
// whichever of its hook and its user line comes first; a user line no
// hook follows opens a turn at the CLI's next signal of it.
func TestSessionTurnWithoutHook(t *testing.T) {
	r := newRig(t, Options{})
	hook := func(name, prompt, promptID string) {
		r.s.OnHook(tuihooks.HookEvent{HookEventName: name, SessionID: r.s.AgentSessionID(), Prompt: prompt, PromptID: promptID})
	}
	r.stream(userLine("typed"))
	hook("UserPromptSubmit", "typed", "p1")
	r.stream(assistantLine("m1", "one"))
	hook("Stop", "", "p1")
	hook("UserPromptSubmit", "typed again", "p2")
	r.stream(userLine("typed again"))
	r.stream(assistantLine("m2", "two"))
	hook("Stop", "", "p2")
	r.stream(userLine("notification"))
	r.stream(assistantLine("m3", "three"))
	hook("Stop", "", "p3")
	sums := summaries(r.events())
	want := []string{"processing_started", "prompt typed", "response one", "processing_finished",
		"processing_started", "prompt typed again", "response two", "processing_finished",
		"background_turn notification", "processing_started", "response three", "processing_finished"}
	if !slices.Equal(sums, want) {
		t.Fatalf("events\n%q\nwant\n%q", sums, want)
	}
}

// A request whose call no hook started (its PreToolUse failed) names the
// call as the dual output did: a deferred tool's call (tool_call) by the
// tool it runs.
func TestSessionDeferredToolFromStream(t *testing.T) {
	rec, err := recordings.Load("mcp")
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, Options{})
	fill := strings.NewReplacer(recordings.Session, r.s.AgentSessionID())
	for _, l := range rec.Lines {
		if l.Kind != recordings.KindStream {
			continue
		}
		data := fill.Replace(string(l.Data))
		switch {
		case strings.Contains(data, `"name":"`+deferredCall+`"`):
			r.stream(data)
		case strings.Contains(data, lineControlRequest):
			r.stream(strings.ReplaceAll(data, `"tool_name":"mcp__koecode__list_tasks"`, `"tool_name":""`))
		}
	}
	evs := r.events()
	i := slices.IndexFunc(evs, func(ev provider.Event) bool { return ev.Kind == provider.EvPermissionRequested })
	if i < 0 || evs[i].Tool != "mcp__koecode__list_tasks" || evs[i].ToolUseID != "call_2_0" {
		t.Fatalf("events %q: want the request about mcp__koecode__list_tasks", summaries(evs))
	}
}

// controlRequestLine is a control_request of request ref about call.
func controlRequestLine(ref, call string) string {
	b, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": ref,
		"request": map[string]any{"subtype": "can_use_tool", "tool_name": "run_shell_command", "tool_use_id": call, "input": map[string]any{"command": "ls"}}})
	return string(b)
}

// controlResponseLine is a control_response of request ref.
func controlResponseLine(ref string, allowed bool) string {
	b, _ := json.Marshal(map[string]any{"type": "control_response",
		"response": map[string]any{"subtype": "success", "request_id": ref, "response": map[string]any{"allowed": allowed}}})
	return string(b)
}

// openRequests runs a turn with two open requests, about call_a (ref r-a)
// and call_b (r-b).
func (r *rig) openRequests() {
	ctx := context.Background()
	if err := r.s.SendPrompt(ctx, provider.Prompt{Text: "go", NewTurn: true}); err != nil {
		r.t.Fatal(err)
	}
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", SessionID: r.s.AgentSessionID(), Prompt: "go", PromptID: "p1"})
	for _, c := range []string{"call_a", "call_b"} {
		r.s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", SessionID: r.s.AgentSessionID(), PromptID: "p1",
			ToolName: "run_shell_command", ToolInput: json.RawMessage(`{"command":"ls"}`), ToolUseID: "toolu_" + c, ToolCallID: c})
		r.stream(controlRequestLine("r-"+strings.TrimPrefix(c, "call_"), c))
	}
}

// Answering one of two open requests never answers the other: the input
// file holds that request's id alone, and the other stays open. Answers
// the file cannot carry (always, an option) are refused, writing nothing;
// a request the terminal answered is not pending.
func TestSessionAnswersOneRequest(t *testing.T) {
	r := newRig(t, Options{})
	r.openRequests()
	ctx := context.Background()
	if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "call_b", Granted: true}); err != nil {
		t.Fatal(err)
	}
	got := r.inputFile()
	if len(got) != 2 || got[1].(map[string]any)["request_id"] != "r-b" || got[1].(map[string]any)["allowed"] != true {
		t.Fatalf("input file %v, want the submit and r-b's answer alone", got)
	}
	for _, a := range []provider.PermissionAnswer{
		{ToolUseID: "call_a", Granted: true, Always: true},
		{ToolUseID: "call_a", Option: new(int)},
	} {
		if err := r.s.AnswerPermission(ctx, a); !errors.Is(err, provider.ErrInvalidAnswer) {
			t.Fatalf("answer %+v: %v, want provider.ErrInvalidAnswer", a, err)
		}
	}
	r.stream(controlResponseLine("r-a", true))
	if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "call_a", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("an answer to the request the terminal answered: %v", err)
	}
	if got := r.inputFile(); len(got) != 2 {
		t.Fatalf("input file %v, want nothing more written", got)
	}
	sums := summaries(r.events())
	if count(sums, "permission_resolved call_a granted") != 1 || count(sums, "permission_resolved call_b") != 0 {
		t.Fatalf("events %q: want call_a granted by the terminal and call_b by the engine's answer", sums)
	}
}

// The engine presses nothing in an idle session, one Ctrl+C for any number
// of cancels of a turn, and nothing once the turn ended (OSC idle).
func TestSessionCancelPressesOnlyCtrlC(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	if err := r.s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("an idle cancel: %v", err)
	}
	if err := r.s.SendPrompt(ctx, provider.Prompt{Text: "go", NewTurn: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("a cancel before the turn started: %v", err)
	}
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", SessionID: r.s.AgentSessionID(), Prompt: "go", PromptID: "p1"})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.s.Cancel(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// A mid-turn idle_prompt before the Ctrl+C would end nothing; this one
	// comes after it.
	r.s.OnProgramStatus(term.ProgramStatus{State: term.StatusIdle, App: app})
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "Notification", SessionID: r.s.AgentSessionID(), NotificationType: notificationIdle})
	if err := r.s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("a cancel after the turn ended: %v", err)
	}
	if got := r.typed(); !slices.Equal(got, []string{cancelKey}) {
		t.Fatalf("typed %q, want one Ctrl+C", got)
	}
	if sums := summaries(r.events()); count(sums, "turn_interrupted") != 1 {
		t.Fatalf("events %q: want one interrupted end", sums)
	}
}

// An idle_prompt in the middle of a turn, with no cancel of the engine's,
// ends nothing; nor does OSC done.
func TestSessionMidTurnRestEndsNothing(t *testing.T) {
	r := newRig(t, Options{})
	r.openRequests()
	r.s.OnProgramStatus(term.ProgramStatus{State: term.StatusDone, App: app})
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "Notification", SessionID: r.s.AgentSessionID(), NotificationType: notificationIdle, PromptID: "p1"})
	if !r.s.Gate.InTurn() {
		t.Fatal("the turn ended")
	}
	if sums := summaries(r.events()); count(sums, "turn_interrupted") != 0 || count(sums, "permission_resolved") != 0 {
		t.Fatalf("events %q: want nothing ended", sums)
	}
}

// Questions go through the engine's ask_user: the provider says so
// (provider.EngineQuestions), its sessions open none of the agent's own,
// and an answer to one is not pending.
func TestSessionQuestions(t *testing.T) {
	var p provider.Provider = New(Options{})
	if eq, ok := p.(provider.EngineQuestions); !ok || !eq.EngineQuestions() {
		t.Fatal("the provider does not ask through the engine's ask_user")
	}
	r := newRig(t, Options{})
	if r.s.Profile.Questions != tuihooks.QuestionsEngine {
		t.Fatal("the profile's questions are not the engine's")
	}
	if err := r.s.AnswerQuestion(context.Background(), provider.QuestionAnswer{ToolUseID: "call_1"}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("AnswerQuestion: %v, want provider.ErrNotPending", err)
	}
}

// A dual output that ends without session_end while the CLI runs ends the
// session as a lost connection: the reply read so far, then
// agent_server_disconnected naming Qwen Code, the turn's end, Done.
func TestSessionLostStream(t *testing.T) {
	server := hooktest.StartServer(t)
	p := New(Options{Typing: fastTyping(), Server: func() (*tuihooks.HookServer, error) { return server, nil },
		Env: []string{defaultsVar + "=" + filepath.Join(t.TempDir(), "none.json")}})
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir(), Cwd: t.TempDir()}
	ps, err := p.Open(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ps.Close() })
	s := ps.(*session)
	s.Attach(&termtest.FakePTY{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go", NewTurn: true}); err != nil {
		t.Fatal(err)
	}
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", SessionID: s.AgentSessionID(), Prompt: "go", PromptID: "p1"})
	for ev := range s.Events() {
		if ev.Kind == provider.EvPromptSubmitted {
			break
		}
	}
	f := openStream(t, s)
	start := `{"type":"system","subtype":"session_start","data":{"session_id":"` + s.AgentSessionID() + `"}}`
	if _, err := f.WriteString(start + "\n" + assistantLine("m1", "partial") + "\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Done not closed after the dual output was lost")
	}
	_ = s.Close()
	var tail []provider.Event
	for ev := range s.Events() {
		if len(tail) > 0 || ev.Kind == provider.EvResponse {
			tail = append(tail, ev)
		}
	}
	if len(tail) != 3 || tail[0].Text != "partial" ||
		tail[1].Kind != provider.EvFailed || tail[1].Error.Code != koewiretexts.CodeAgentServerDisconnected || tail[1].Error.Args["agent"] != Name ||
		tail[2].Kind != provider.EvProcessingFinished {
		t.Fatalf("events after the dual output was lost %q; want the reply, %s naming %s, the turn's end",
			summaries(tail), koewiretexts.CodeAgentServerDisconnected, Name)
	}
}

// The history is the reader the provider was given, for the session's
// conversation: the provider's (provider.HistoryReader) and the session's.
func TestSessionHistory(t *testing.T) {
	var asked []string
	history := func(_ context.Context, cfg provider.SessionConfig) ([]koewire.ChatItem, error) {
		asked = append(asked, cfg.AgentSessionID)
		return []koewire.ChatItem{{ID: "i1"}}, nil
	}
	p := New(Options{History: history})
	if items, err := p.History(context.Background(), provider.SessionConfig{}); err != nil || items != nil {
		t.Fatalf("no conversation: %v %v", items, err)
	}
	if items, err := p.History(context.Background(), provider.SessionConfig{AgentSessionID: "c1"}); err != nil || len(items) != 1 {
		t.Fatalf("History: %v %v", items, err)
	}
	r := newRig(t, Options{History: history})
	if items, err := r.s.History(context.Background()); err != nil || len(items) != 1 {
		t.Fatalf("the session's History: %v %v", items, err)
	}
	if want := []string{"c1", r.s.AgentSessionID()}; !slices.Equal(asked, want) {
		t.Fatalf("asked %q, want %q", asked, want)
	}
	if items, err := New(Options{}).History(context.Background(), provider.SessionConfig{AgentSessionID: "c1"}); err != nil || items != nil {
		t.Fatalf("with no reader: %v %v", items, err)
	}
}

// A new conversation's first prompt goes on the input file once the CLI
// started it (SessionStart), never as an argument; a resumed one sends
// none, and resumes by --resume.
func TestSessionFirstPrompt(t *testing.T) {
	server := hooktest.StartServer(t)
	opts := Options{Typing: fastTyping(), Server: func() (*tuihooks.HookServer, error) { return server, nil },
		Env: []string{defaultsVar + "=" + filepath.Join(t.TempDir(), "none.json")}}
	for _, resume := range []string{"", "c1"} {
		cfg := provider.SessionConfig{SessionID: "S" + resume, StateDir: t.TempDir(), Cwd: t.TempDir(), AgentSessionID: resume, InitialPrompt: "first"}
		ps, err := New(opts).Open(context.Background(), cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		s := ps.(*session)
		evs := drainEvents(s)
		if launchHas(s, "first") || launchHas(s, "--resume", "c1") != (resume != "") {
			t.Fatalf("launch %q", s.Spec.Args)
		}
		input := filepath.Join(hookInstall.Folder(cfg.StateDir, cfg.SessionID), inputFile)
		if data, _ := os.ReadFile(input); len(data) != 0 {
			t.Fatalf("input before the CLI started: %q", data)
		}
		for range 2 {
			s.OnHook(tuihooks.HookEvent{HookEventName: "SessionStart", SessionID: s.AgentSessionID(), Source: "startup"})
		}
		data, _ := os.ReadFile(input)
		want := ""
		if resume == "" {
			want = `{"type":"submit","text":"first"}` + "\n"
		}
		if string(data) != want {
			t.Fatalf("resume %q: input %q, want %q", resume, data, want)
		}
		_ = s.Close()
		<-evs
	}
}

// The provider: the ACP agent's sessions with an agent terminal, opened on
// the engine's hook server, which it neither starts nor closes.
func TestProvider(t *testing.T) {
	p := New(Options{})
	if p.Kind() != koewire.AgentProviderAcp {
		t.Fatalf("Kind %q", p.Kind())
	}
	want := []koewire.ProviderCapability{koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityPTYTerminal,
		koewire.ProviderCapabilityHooks, koewire.ProviderCapabilityToolDeny, koewire.ProviderCapabilityResume,
		koewire.ProviderCapabilityCrossSessionMessaging, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAskUserQuestion}
	if got := p.Capabilities(); !slices.Equal(got, want) {
		t.Fatalf("Capabilities %q, want %q", got, want)
	}
	if _, err := p.Open(context.Background(), provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}, nil); err == nil {
		t.Fatal("opened with no hook server")
	}
	failed := errors.New("no server")
	p = New(Options{Server: func() (*tuihooks.HookServer, error) { return nil, failed }})
	if _, err := p.Open(context.Background(), provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}, nil); !errors.Is(err, failed) {
		t.Fatalf("Open: %v", err)
	}
	if _, err := p.Open(context.Background(), provider.SessionConfig{}, nil); err == nil {
		t.Fatal("opened with no state directory")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	// A machine defaults file that cannot be read fails the open.
	server := hooktest.StartServer(t)
	bad := filepath.Join(t.TempDir(), "defaults.json")
	if err := os.WriteFile(bad, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	p = New(Options{Server: func() (*tuihooks.HookServer, error) { return server, nil }, Env: []string{defaultsVar + "=" + bad}})
	if _, err := p.Open(context.Background(), provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}, nil); !errors.Is(err, ErrMachineDefaults) {
		t.Fatalf("Open with an unreadable machine defaults file: %v", err)
	}
}
