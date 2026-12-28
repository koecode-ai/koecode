// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// Exercise the real terminal (including ConPTY), input gate, persistent
// message queue and alerts with the same text as a hint and a draft.
func TestServePlanNoticeEditor(t *testing.T) {
	for _, draft := range []bool{false, true} {
		text := "how is the plan going"
		name := "draft"
		if !draft {
			name = "hint"
			text = "\x1b[2m" + text + "\x1b[0m"
		}
		t.Run(name, func(t *testing.T) {
			const box = "\r\n──────\r\n❯ "
			const end = "\r\n──────\r\n"
			steps := []script.Step{script.Print("\r\neditor-ready" + box + text + end)}
			if draft {
				// A redraw without another client input event, as when clearing a
				// restored editor. Only terminal output can wake the queue here.
				steps = append(steps, script.Step{AwaitKey: true, Default: []script.Step{script.Print(box + end)}})
			}
			r := startServe(t, script.Script{Steps: steps, Turns: [][]script.Step{{script.Print("\r\nreceived {{prompt}}\r\n"), script.Stop()}}})
			testutil.SetHome(t, t.TempDir())
			c := r.dialKoeWire(t)
			koe := rpctest.Decode[koewire.KoeEnsureResult](t, c.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
			waitState(t, r, koe.ID, "ready")
			e := r.engine
			terminal, err := e.mgr.RunningTerminal(koe.ID, term.SlotAgent)
			if err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, "editor", 10*time.Second, func() bool { return slices.Contains(terminal.ScreenText(), "editor-ready") })
			if h := e.mgr.CanTakeInput(koe.ID); h.Has(session.HoldInputBox) != draft {
				t.Fatalf("holds %v, draft %v", h, draft)
			}
			rec, err := e.planSvc.Store().Create("6f1d2c3b-4a5e-4f60-8b7c-9d0e1f2a3b4c", func(rec *plans.Record) error {
				rec.Plan.Title = "Editor"
				rec.Plan.Status = koewire.PlanStatusCompleted
				rec.Plan.FinishedAt = new(time.Now().UnixMilli())
				rec.Plan.Run = &koewire.PlanRunInfo{Branch: "plan/editor", Owner: new(koewire.PlanOwnerKindKoe)}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			id := rec.Plan.ID
			alerted := func() bool {
				for _, a := range e.alerts.InForce() {
					if a.Reason == koewire.AlertReasonPlanFinished && a.PlanID != nil && *a.PlanID == id {
						return true
					}
				}
				return false
			}
			e.notices.Post(koe.ID, plans.Notice{Header: rec.Plan.Title, Line: "completed", PlanID: id})
			e.notices.Flush()
			e.messages.Settle()
			if draft {
				if !e.queueHoldsPlan(koe.ID, id) {
					t.Fatal("notice did not wait for the draft")
				}
				testutil.Eventually(t, "plan_finished alert while the draft holds the notice", 5*time.Second, alerted)
				if err := terminal.WriteWait(t.Context(), []byte("x")); err != nil {
					t.Fatal(err)
				}
			}
			testutil.Eventually(t, "Koe received the plan notice", 15*time.Second, func() bool {
				return strings.Contains(strings.Join(terminal.ScreenText(), "\n"), "received [KoeCode]") && !e.queueHoldsPlan(koe.ID, id) && !alerted()
			})
		})
	}
}
