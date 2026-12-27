// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages_test

import (
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
)

// While an entry's report is told, Holds still sees the entry (no one
// reads it as gone before its report says what became of it); Settled
// hears it once Holds no longer does, so whoever decided by Holds during
// the report (a plan's block, when the turn that took the message ended
// before its report) works it out again.
func TestSettledAfterHoldsLetsGo(t *testing.T) {
	e := newEngine()
	var (
		mu                 sync.Mutex
		svc                *messages.Service
		inReport, inSettle []bool
	)
	holds := func() bool {
		return svc.Holds(idB, func(m messages.Entry) bool { return m.Origin.Kind == provenance.KindPlan })
	}
	r := newRig(t, e, func(cfg *messages.Config) {
		cfg.Report = func(messages.Report) {
			h := holds()
			mu.Lock()
			inReport = append(inReport, h)
			mu.Unlock()
		}
		cfg.Settled = func(rep messages.Report) {
			h := holds()
			mu.Lock()
			inSettle = append(inSettle, h)
			mu.Unlock()
			if !rep.Delivered {
				t.Errorf("settled %+v", rep)
			}
		}
	})
	svc = r.s
	r.s.Post(messages.Entry{Target: idB, Text: "plan notice", Kind: messages.KindNotice, Origin: provenance.Plan("p"), Refs: []string{"p"}})
	r.s.Settle()
	mu.Lock()
	defer mu.Unlock()
	if len(inReport) != 1 || !inReport[0] {
		t.Fatalf("Holds during the report: %v, want [true]", inReport)
	}
	if len(inSettle) != 1 || inSettle[0] {
		t.Fatalf("Holds when settled: %v, want [false]", inSettle)
	}
}
