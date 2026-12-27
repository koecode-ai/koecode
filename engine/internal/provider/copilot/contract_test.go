// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"os"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
)

func TestContract(t *testing.T) {
	var r *replay
	complete := func(id string) {
		var rec record
		rec.Type = "permission.completed"
		rec.Data.RequestID = id
		rec.Data.Result.Kind = "approved"
		r.mu.Lock()
		r.reduce(rec)
		r.mu.Unlock()
	}
	providertest.CheckContract(t, providertest.Contract{
		Idle: func(t *testing.T) provider.Session { return startReplay(t, "allow").Session },
		Asking: func(t *testing.T) (provider.Session, string, string) {
			r = startReplay(t, "allow")
			r.report(0)
			r.hook(1)
			r.hook(0)
			r.report(1)
			r.hook(2)
			r.lines(true)
			r.report(2)
			r.ReceiveHook(tuihooks.HookEvent{HookEventName: "PreToolUse", SessionID: r.AgentSessionID(), ToolUseID: "other", ToolName: "bash"})
			var rec record
			rec.Type = "permission.requested"
			rec.Data.RequestID = "second"
			rec.Data.PermissionRequest.ToolCallID = "other"
			r.mu.Lock()
			r.reduce(rec)
			r.mu.Unlock()
			return r.Session, "call_1", "other"
		},
		ResolveNewer: func() {
			if r.p.Len() != 0 {
				r.t.Fatal("ambiguous permission sent")
			}
			complete("second")
			go func() {
				for {
					select {
					case <-r.Done():
						return
					case <-r.p.wrote:
						_, req, err := r.Requests.Answering("call_1")
						if err == nil && req.Typed {
							complete(req.Ref)
							return
						}
					}
				}
			}()
		},
	})
}

func TestCopilotLateReplyBeforeDone(t *testing.T) {
	r := startReplay(t, "allowed")
	r.report(0)
	r.hook(1)
	r.hook(0)
	r.hook(4)
	if err := os.WriteFile(r.log.Path(), []byte("{\"type\":\"assistant.message\",\"data\":{\"content\":\"done\",\"model\":\"live\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !r.Gate.InTurn() {
		t.Fatal("closed on Stop")
	}
	r.report(2)
	if r.Gate.InTurn() {
		t.Fatal("still running after done")
	}
	timer := time.After(time.Second)
	seen := false
	for {
		select {
		case ev := <-r.Events():
			if ev.Kind == provider.EvResponse {
				seen = ev.Model == "live"
			}
			if ev.Kind == provider.EvProcessingFinished {
				if !seen {
					t.Fatal("finished before buffered reply")
				}
				return
			}
		case <-timer:
			t.Fatal("missing Stop")
		}
	}
}

func TestCopilotStopBoundaries(t *testing.T) {
	for _, boundary := range []string{"idle", "error", "UserPromptSubmit"} {
		t.Run(boundary, func(t *testing.T) {
			r := startReplay(t, "allowed")
			r.report(0)
			r.hook(1)
			r.hook(0)
			r.next(provider.EvStarted)
			r.next(provider.EvProcessingStarted)
			r.next(provider.EvPromptSubmitted)
			r.report(2)
			if !r.Gate.InTurn() {
				t.Fatal("done before Stop closed the turn")
			}
			r.hook(4)
			if !r.Gate.InTurn() {
				t.Fatal("Stop reused a stale done")
			}
			if boundary == "UserPromptSubmit" {
				r.ReceiveHook(tuihooks.HookEvent{HookEventName: boundary, SessionID: r.AgentSessionID(), Prompt: "next"})
			} else {
				r.OnProgramStatus(term.ProgramStatus{App: "copilot", State: boundary})
			}
			r.next(provider.EvProcessingFinished)
			if r.Gate.InTurn() != (boundary == "UserPromptSubmit") {
				t.Fatal("unexpected turn state")
			}
		})
	}
}
