// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// requestRig is a Claude Code session fed hooks and transcript lines by
// hand, typing into a fake terminal, its warnings logged to log.
type requestRig struct {
	s   *session
	pty *fakePTY
	mu  sync.Mutex
	log bytes.Buffer
}

func newRequestRig(t *testing.T) *requestRig {
	t.Helper()
	r := &requestRig{pty: &fakePTY{}}
	logger := slog.New(slog.NewTextHandler(lockedWriter{&r.mu, &r.log}, nil))
	server, err := tuihooks.StartHookServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	r.s = newSession(provider.SessionConfig{StateDir: t.TempDir(), SessionID: "S"}, Options{Typing: fastTyping(), Logger: logger})
	r.s.p = &Provider{}
	r.s.Route, err = server.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "S", AgentSessionID: "a", Cwd: t.TempDir(), Sink: r.s.OnHook}))
	if err != nil {
		t.Fatal(err)
	}
	r.s.Attach(r.pty)
	t.Cleanup(func() { _ = r.s.Close() })
	return r
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (r *requestRig) logged() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.log.String()
}

// call starts tool call id of tool with input in (PreToolUse); agent is
// its subagent's id, "" on the main thread.
func (r *requestRig) call(id, tool, in, agent string) {
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: tool, ToolUseID: id, ToolInput: json.RawMessage(in), AgentID: agent})
}

// ask is the main thread's PermissionRequest for tool with input in: no
// tool_use_id.
func (r *requestRig) ask(tool, in string) { r.askAs(tool, in, "") }

// askAs is the PermissionRequest of subagent agent ("" the main thread),
// which carries its agent_id as every hook of a subagent does.
func (r *requestRig) askAs(tool, in, agent string) {
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: tool, ToolInput: json.RawMessage(in), AgentID: agent})
}

func (r *requestRig) typed() string {
	writes, _, _ := r.pty.Typed()
	return strings.Join(writes, "|")
}

// requested are the ids of the EvPermissionRequested in evs, in order.
func requested(evs []provider.Event) []string {
	var ids []string
	for _, e := range evs {
		if e.Kind == provider.EvPermissionRequested {
			ids = append(ids, e.ToolUseID)
		}
	}
	return ids
}

// resolutions are the EvPermissionResolved in evs, as «id:outcome»
// (granted, denied, closed).
func resolutions(evs []provider.Event) []string {
	var out []string
	for _, e := range evs {
		if e.Kind == provider.EvPermissionResolved {
			out = append(out, e.ToolUseID+":"+outcomeNames[e.Resolution])
		}
	}
	return out
}

var outcomeNames = map[provider.PermissionOutcome]string{
	provider.PermissionGranted: "granted",
	provider.PermissionDenied:  "denied",
	provider.PermissionClosed:  "closed",
}

// Two parallel Bash calls both need permission, and the PermissionRequest
// hook names no call. Each request is paired by tool and input with its own
// call, in the order the CLI asks them; the inputs compare as JSON values,
// not bytes.
func TestParallelRequestsPairWithTheirCalls(t *testing.T) {
	r := newRequestRig(t)
	r.call("toolu_A", "Bash", `{"command":"ls","description":"list"}`, "")
	r.call("toolu_B", "Bash", `{"command":"pwd"}`, "")
	r.ask("Bash", `{ "description": "list", "command": "ls" }`)
	r.ask("Bash", `{"command":"pwd"}`)
	evs := emitted(t, r.s)
	if got := requested(evs); strings.Join(got, ",") != "toolu_A,toolu_B" {
		t.Fatalf("requests reported %v, want toolu_A then toolu_B", got)
	}
	if strings.Contains(r.logged(), "no open tool call") {
		t.Fatalf("a paired request was logged unpaired: %s", r.logged())
	}

	// Asked out of order, they still pair by input.
	r = newRequestRig(t)
	r.call("toolu_A", "Bash", `{"command":"ls"}`, "")
	r.call("toolu_B", "Bash", `{"command":"pwd"}`, "")
	r.ask("Bash", `{"command":"pwd"}`)
	r.ask("Bash", `{"command":"ls"}`)
	if got := requested(emitted(t, r.s)); strings.Join(got, ",") != "toolu_B,toolu_A" {
		t.Fatalf("requests reported %v, want toolu_B then toolu_A", got)
	}
}

// With toolu_A and toolu_B open, the client answers toolu_A and then toolu_B:
// both answers type their keys.
func TestParallelRequestsAnsweredInOrder(t *testing.T) {
	r := newRequestRig(t)
	ctx := context.Background()
	r.call("toolu_A", "Bash", `{"command":"ls"}`, "")
	r.call("toolu_B", "Bash", `{"command":"pwd"}`, "")
	r.ask("Bash", `{"command":"ls"}`)
	r.ask("Bash", `{"command":"pwd"}`)
	if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "toolu_A", Granted: true}); err != nil {
		t.Fatalf("answer to toolu_A: %v", err)
	}
	if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "toolu_B"}); err != nil {
		t.Fatalf("answer to toolu_B: %v", err)
	}
	if got := r.typed(); got != "1|"+keyEscape {
		t.Fatalf("keys = %q, want allow then deny", got)
	}
	// Answered by the engine, they close without a report: their calls'
	// ends report nothing.
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "PostToolUse", ToolName: "Bash", ToolUseID: "toolu_A"})
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionDenied", ToolName: "Bash", ToolUseID: "toolu_B"})
	if got := resolutions(emitted(t, r.s)); len(got) != 0 {
		t.Fatalf("requests the engine answered were reported closed: %v", got)
	}
}

// The CLI shows its oldest request, and keys answer that one. An answer to
// toolu_B while toolu_A is open types nothing and is ErrNotPending; both stay
// open, and each is answered in its turn.
func TestOnlyTheOldestRequestIsAnswered(t *testing.T) {
	r := newRequestRig(t)
	ctx := context.Background()
	r.call("toolu_A", "Bash", `{"command":"ls"}`, "")
	r.call("toolu_B", provider.QuestionTool, `{"questions":[]}`, "")
	r.ask("Bash", `{"command":"ls"}`)
	r.ask(provider.QuestionTool, `{"questions":[]}`)
	if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "toolu_B", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer to the newer request: %v, want ErrNotPending", err)
	}
	if err := r.s.AnswerQuestion(ctx, provider.QuestionAnswer{ToolUseID: "toolu_B", Option: 0}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("question answer to the newer request: %v, want ErrNotPending", err)
	}
	if got := r.typed(); got != "" {
		t.Fatalf("keys typed for a request the CLI does not show: %q", got)
	}
	if err := r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "toolu_A", Granted: true}); err != nil {
		t.Fatalf("answer to the oldest: %v", err)
	}
	// toolu_B, the question, is now the one shown.
	if err := r.s.AnswerQuestion(ctx, provider.QuestionAnswer{ToolUseID: "toolu_B", Option: 1}); err != nil {
		t.Fatalf("answer to toolu_B once oldest: %v", err)
	}
	if got := r.typed(); got != "1|2" {
		t.Fatalf("keys = %q", got)
	}
}

// A request answered or closed outside the engine is reported closed
// (EvPermissionResolved) by its own id: granted when its call ran or failed
// (allowed in the terminal), denied when its call was denied or refused in
// the transcript, and closed, with no outcome known, for every open request
// of the main thread when the CLI's turn ends, a prompt starts one, or the
// conversation starts or ends.
func TestRequestsReportedClosed(t *testing.T) {
	open := func(r *requestRig, ids ...string) {
		for _, id := range ids {
			r.call(id, "Bash", fmt.Sprintf(`{"command":%q}`, id), "")
		}
		for _, id := range ids {
			r.ask("Bash", fmt.Sprintf(`{"command":%q}`, id))
		}
	}
	for _, c := range []struct {
		name  string
		close func(r *requestRig)
		want  string
	}{
		{"PostToolUse", func(r *requestRig) {
			r.s.OnHook(tuihooks.HookEvent{HookEventName: "PostToolUse", ToolName: "Bash", ToolUseID: "toolu_B"})
		}, "toolu_B:granted"},
		{"PostToolUseFailure", func(r *requestRig) {
			r.s.OnHook(tuihooks.HookEvent{HookEventName: "PostToolUseFailure", ToolName: "Bash", ToolUseID: "toolu_A"})
		}, "toolu_A:granted"},
		{"PermissionDenied", func(r *requestRig) {
			r.s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionDenied", ToolName: "Bash", ToolUseID: "toolu_A"})
		}, "toolu_A:denied"},
		{"Interrupt", func(r *requestRig) {
			r.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", Reason: "stop"})
		}, "toolu_A:closed,toolu_B:closed"},
		{"Interrupt of a refusal", func(r *requestRig) {
			r.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", Reason: interruptRefused})
		}, "toolu_A:denied,toolu_B:closed"},
		{"Stop", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "Stop"}) }, "toolu_A:closed,toolu_B:closed"},
		{"StopFailure", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "StopFailure"}) }, "toolu_A:closed,toolu_B:closed"},
		{"UserPromptSubmit", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "next"}) }, "toolu_A:closed,toolu_B:closed"},
		{"SessionStart", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "SessionStart", Source: "clear"}) }, "toolu_A:closed,toolu_B:closed"},
		{"SessionEnd", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "SessionEnd", Reason: "clear"}) }, "toolu_A:closed,toolu_B:closed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRequestRig(t)
			open(r, "toolu_A", "toolu_B")
			emitted(t, r.s)
			c.close(r)
			evs := emitted(t, r.s)
			if got := strings.Join(resolutions(evs), ","); got != c.want {
				t.Fatalf("resolved %q, want %q", got, c.want)
			}
			// A closed request is reported before the turn's end it causes.
			for i, e := range evs {
				if e.Kind == provider.EvPermissionResolved {
					continue
				}
				for _, later := range evs[i:] {
					if later.Kind == provider.EvPermissionResolved {
						t.Fatalf("a resolution after the hook's own events: %+v", evs)
					}
				}
				break
			}
			// What stays open is answerable, what closed is not.
			for _, id := range []string{"toolu_A", "toolu_B"} {
				closed := strings.Contains(c.want, id+":")
				err := r.s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: id, Granted: true})
				if closed != errors.Is(err, provider.ErrNotPending) {
					t.Fatalf("answer to %s (closed %v): %v", id, closed, err)
				}
				if err == nil {
					break
				}
			}
		})
	}
}

// Identical parallel calls (same tool, same input): each request pairs
// with the oldest call started that has none yet, the CLI's own order.
// The second call's end closes only its own request.
func TestIdenticalParallelCalls(t *testing.T) {
	r := newRequestRig(t)
	r.call("toolu_A", "Bash", `{"command":"ls"}`, "")
	r.call("toolu_B", "Bash", `{"command":"ls"}`, "sub1")
	r.ask("Bash", `{"command":"ls"}`)
	r.askAs("Bash", `{"command":"ls"}`, "sub1")
	evs := emitted(t, r.s)
	var asked []provider.Event
	for _, e := range evs {
		if e.Kind == provider.EvPermissionRequested {
			asked = append(asked, e)
		}
	}
	if len(asked) != 2 || asked[0].ToolUseID != "toolu_A" || asked[0].SubagentID != "" ||
		asked[1].ToolUseID != "toolu_B" || asked[1].SubagentID != "sub1" {
		t.Fatalf("requests %+v, want toolu_A (main) then toolu_B (sub1)", asked)
	}
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "PostToolUse", ToolName: "Bash", ToolUseID: "toolu_B", AgentID: "sub1"})
	if got := strings.Join(resolutions(emitted(t, r.s)), ","); got != "toolu_B:granted" {
		t.Fatalf("resolved %q, want toolu_B only", got)
	}
	if err := r.s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "toolu_A", Granted: true}); err != nil {
		t.Fatalf("toolu_A after toolu_B closed: %v", err)
	}
}

// A request no open call matches (no PreToolUse, or another input) is
// still reported, since the CLI waits on it: with an id of the
// provider's, unique in the session, and a warning naming the tool. An
// answer or the turn's end closes it.
func TestUnpairedRequest(t *testing.T) {
	r := newRequestRig(t)
	r.call("toolu_A", "Bash", `{"command":"ls"}`, "")
	r.ask("Bash", `{"command":"rm -rf x"}`)
	r.ask("Edit", `{"file_path":"/a"}`)
	ids := requested(emitted(t, r.s))
	if len(ids) != 2 || ids[0] == "" || ids[1] == "" || ids[0] == ids[1] || ids[0] == "toolu_A" {
		t.Fatalf("unpaired requests got ids %q", ids)
	}
	if log := r.logged(); !strings.Contains(log, "tool=Bash") || !strings.Contains(log, "tool=Edit") || !strings.Contains(log, "level=WARN") {
		t.Fatalf("log = %q, want a warning naming each tool", log)
	}
	if err := r.s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ids[0]}); err != nil {
		t.Fatalf("answer to the unpaired request: %v", err)
	}
	// toolu_A's call is still unpaired: a request with its input pairs.
	r.ask("Bash", `{"command":"ls"}`)
	if got := requested(emitted(t, r.s)); len(got) != 1 || got[0] != "toolu_A" {
		t.Fatalf("request after the unpaired ones = %v", got)
	}
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "Stop"})
	if got := strings.Join(resolutions(emitted(t, r.s)), ","); got != ids[1]+":closed,toolu_A:closed" {
		t.Fatalf("Stop resolved %q", got)
	}
}

// A main-thread call the turn's end left open (interrupted, no
// PostToolUse) does not take the request of a later call with the same
// input; a background subagent's call outlives the main turn.
func TestTurnEndForgetsTheMainThreadsCalls(t *testing.T) {
	r := newRequestRig(t)
	r.call("toolu_old", "Bash", `{"command":"ls"}`, "")
	r.call("toolu_sub", "Bash", `{"command":"pwd"}`, "sub1")
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", Reason: "stop"})
	r.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "again"})
	r.call("toolu_new", "Bash", `{"command":"ls"}`, "")
	r.ask("Bash", `{"command":"ls"}`)
	r.askAs("Bash", `{"command":"pwd"}`, "sub1")
	if got := requested(emitted(t, r.s)); strings.Join(got, ",") != "toolu_new,toolu_sub" {
		t.Fatalf("requests %v, want toolu_new then toolu_sub", got)
	}
}

// A background subagent's request outlives the main thread's turn: the main
// thread's Stop (and StopFailure, UserPromptSubmit, SessionStart, an
// Interrupt) closes only the main thread's requests. The subagent's stays
// open and can be answered, and the end of the conversation (SessionEnd)
// closes it. A request pairs only with a call of its own subagent, even when
// the main thread started an identical call first.
func TestMainThreadStopKeepsABackgroundSubagentsRequest(t *testing.T) {
	for _, end := range []struct {
		name string
		hook func(r *requestRig)
	}{
		{"Stop", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "Stop"}) }},
		{"StopFailure", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "StopFailure"}) }},
		{"UserPromptSubmit", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "next"}) }},
		{"Interrupt", func(r *requestRig) { r.s.OnHook(tuihooks.HookEvent{HookEventName: "Interrupt", Reason: "stop"}) }},
	} {
		t.Run(end.name, func(t *testing.T) {
			r := newRequestRig(t)
			r.call("toolu_main", "Bash", `{"command":"ls"}`, "")
			r.call("toolu_sub", "Bash", `{"command":"ls"}`, "sub1")
			r.askAs("Bash", `{"command":"ls"}`, "sub1")
			r.ask("Bash", `{"command":"ls"}`)
			var asked []provider.Event
			for _, e := range emitted(t, r.s) {
				if e.Kind == provider.EvPermissionRequested {
					asked = append(asked, e)
				}
			}
			if len(asked) != 2 || asked[0].ToolUseID != "toolu_sub" || asked[0].ToolCallID != "toolu_sub" || asked[0].SubagentID != "sub1" ||
				asked[1].ToolUseID != "toolu_main" || asked[1].ToolCallID != "toolu_main" || asked[1].SubagentID != "" {
				t.Fatalf("requests %+v, want toolu_sub (sub1) then toolu_main", asked)
			}
			end.hook(r)
			if got := strings.Join(resolutions(emitted(t, r.s)), ","); got != "toolu_main:closed" {
				t.Fatalf("the main thread's end resolved %q, want toolu_main only", got)
			}
			if err := r.s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: "toolu_sub", Granted: true}); err != nil {
				t.Fatalf("answer to the subagent's request after the main turn: %v", err)
			}
		})
	}
	t.Run("SessionEnd", func(t *testing.T) {
		r := newRequestRig(t)
		r.call("toolu_sub", "Bash", `{"command":"ls"}`, "sub1")
		r.askAs("Bash", `{"command":"ls"}`, "sub1")
		emitted(t, r.s)
		r.s.OnHook(tuihooks.HookEvent{HookEventName: "SessionEnd", Reason: "other"})
		if got := strings.Join(resolutions(emitted(t, r.s)), ","); got != "toolu_sub:closed" {
			t.Fatalf("the conversation's end resolved %q, want toolu_sub", got)
		}
	})
}
