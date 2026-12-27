// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestTurnOutlastsTheCallTimeout: session/prompt lasts the turn, however
// long: a turn that works, and waits for a permission, past the
// connection's call timeout ends when the agent ends it, its permission
// still open until the user answers, with no failure.
func TestTurnOutlastsTheCallTimeout(t *testing.T) {
	const timeout = 300 * time.Millisecond
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Sleep: (2 * timeout).String()},
		{ToolCall: &script.ToolCall{ID: "tool-1", Title: "Edit main.go", Kind: "edit"}},
		permissionStep(`{"toolCallId":"tool-1"}`, false),
		{Text: "done"},
	}}}})
	r.p.opts.CallTimeout = timeout
	s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "work long"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvPermissionRequested)
	time.Sleep(2 * timeout)
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: evs[len(evs)-1].ToolUseID, Granted: true}); err != nil {
		t.Fatalf("the permission was closed before the answer: %v", err)
	}
	evs = append(evs, until(t, s, provider.EvProcessingFinished)...)
	if f := of(evs, provider.EvFailed); len(f) != 0 {
		t.Errorf("the turn failed: %+v", f)
	}
	if rep := of(evs, provider.EvResponse); len(rep) != 1 || rep[0].Text != "done" {
		t.Errorf("replies %+v", rep)
	}
	if end := of(evs, provider.EvProcessingFinished); end[0].Reason != "end_turn" {
		t.Errorf("the turn ended with %q, want end_turn", end[0].Reason)
	}
	if ans := script.Answers(t, r.log, "session/request_permission"); len(ans) != 1 || outcome(t, ans[0]) != "a1" {
		t.Errorf("permission answers %+v", ans)
	}
}

// TestSlowReplayOutlastsTheStart: reopening a conversation with
// session/load, whose replay comes slowly and lasts longer than the
// start's bound, but never stops for the call timeout, opens it: the
// start's bound ends with initialize, and the replay is bounded only by
// the agent's silence.
func TestSlowReplayOutlastsTheStart(t *testing.T) {
	const bound = 2 * time.Second
	const pause = 250 * time.Millisecond
	r := newRig(t, script.Script{NoResume: true, ReplayPause: pause.String()})
	r.p.Opts.StartTimeout = bound
	r.p.opts.CallTimeout = bound
	s := r.mustOpen(provider.SessionConfig{})
	id := until(t, s, provider.EvStarted)[0].AgentSessionID
	const prompts = 6
	for range prompts {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hello"}); err != nil {
			t.Fatal(err)
		}
		until(t, s, provider.EvProcessingFinished)
	}
	_ = s.Close()

	start := time.Now()
	ps, err := r.Open(r.p, nil, "s2", provider.SessionConfig{Agent: "fake", AgentSessionID: id})
	if err != nil {
		t.Fatalf("after %v: %v", time.Since(start), err)
	}
	if took := time.Since(start); took < bound {
		t.Fatalf("the replay took %v, not past the start's bound %v", took, bound)
	}
	if evs := until(t, ps, provider.EvStarted); evs[len(evs)-1].Source != provider.SourceResume {
		t.Fatalf("not reopened: %+v", evs[len(evs)-1])
	}
	_ = ps.Close()
}

// TestTwoPromptsAtOnce: two prompts sent together start one turn: the
// other is refused as busy, and the agent gets one session/prompt.
func TestTwoPromptsAtOnce(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{{Sleep: "300ms"}, {Text: "done"}}}}})
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = s.SendPrompt(context.Background(), provider.Prompt{Text: "go"})
		}()
	}
	close(start)
	wg.Wait()
	busy := 0
	for _, err := range errs {
		switch {
		case errors.Is(err, errBusy):
			busy++
		case err != nil:
			t.Fatalf("prompt: %v", err)
		}
	}
	if busy != 1 {
		t.Fatalf("%d prompts refused as busy, want 1: %v", busy, errs)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	if n := len(of(evs, provider.EvProcessingStarted)); n != 1 {
		t.Errorf("%d turns started", n)
	}
	if sent := script.Requests(t, r.log, "session/prompt"); len(sent) != 1 {
		t.Errorf("%d session/prompt sent", len(sent))
	}
}

// TestTerminalInPlanMode: terminal/create is refused in plan mode, and a
// plan agent's outside its worktree; in its worktree it runs.
func TestTerminalInPlanMode(t *testing.T) {
	create := func(cwd string) script.Step {
		params, _ := json.Marshal(map[string]any{"command": "true", "cwd": cwd})
		return script.Step{Request: &script.Request{Method: "terminal/create", Params: params}}
	}
	for _, c := range []struct {
		name, dir string
		mode      koewire.PermissionMode
		planAgent bool
		ok        bool
	}{
		{"plan mode", "{{cwd}}", koewire.PermissionModePlan, false, false},
		{"plan agent outside", "/", "", true, false},
		{"plan agent in its worktree", "{{cwd}}", "", true, true},
		{"default", "{{cwd}}", koewire.PermissionModeDefault, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{create(c.dir), {Text: "done"}}}}})
			cfg := provider.SessionConfig{PermissionMode: c.mode}
			if c.planAgent {
				cfg.PlanAgent = &provider.PlanPolicy{Dir: r.Cwd}
			}
			s := r.mustOpen(cfg)
			prompt(t, s, "run")
			ans := script.Answers(t, r.log, "terminal/create")
			if len(ans) != 1 || (ans[0].Error == nil) != c.ok {
				t.Fatalf("terminal/create %+v, want ok %v", ans, c.ok)
			}
		})
	}
}
