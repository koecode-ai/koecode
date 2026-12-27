// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"testing"

	"koecode.ai/engine/internal/term"
)

// The adapter keeps only the agent's own reports: not the probe's answer,
// another app's, nor a record other than the root one; one that names no
// app is the agent's. The agent reports from its first report. Each report
// says the state before it, whether the agent is at rest by its own
// states, and working after blocked is the call going on. With done not
// among the agent's states at rest (Qwen Code reports done in the middle
// of a turn), done is not at rest.
func TestProgramStatusAdapter(t *testing.T) {
	p := ProgramStatus{App: "qwen-code", AtRest: []string{term.StatusIdle}}
	for _, r := range []term.ProgramStatus{
		{Probe: true},
		{State: term.StatusBlocked, App: "brew"},
		{State: term.StatusBlocked, App: "qwen-code", ID: "worker"},
	} {
		if _, ok := p.Report(r); ok {
			t.Fatalf("%+v taken for the agent's", r)
		}
	}
	if p.Reporting() {
		t.Fatal("reporting before any report of the agent's")
	}
	steps := []struct {
		r            term.ProgramStatus
		prev         string
		atRest, went bool
	}{
		{term.ProgramStatus{State: term.StatusIdle, App: "qwen-code"}, "", true, false},
		{term.ProgramStatus{State: term.StatusWorking}, term.StatusIdle, false, false},
		{term.ProgramStatus{State: term.StatusDone, App: "qwen-code"}, term.StatusWorking, false, false},
		{term.ProgramStatus{State: term.StatusBlocked, Kind: "permission", App: "qwen-code"}, term.StatusDone, false, false},
		{term.ProgramStatus{State: term.StatusWorking, App: "qwen-code"}, term.StatusBlocked, false, true},
		{term.ProgramStatus{State: term.StatusWorking, App: "qwen-code"}, term.StatusWorking, false, false},
		{term.ProgramStatus{State: term.StatusIdle, App: "qwen-code"}, term.StatusWorking, true, false},
	}
	for i, st := range steps {
		got, ok := p.Report(st.r)
		if !ok {
			t.Fatalf("step %d: %+v not taken", i, st.r)
		}
		if got.State != st.r.State || got.Kind != st.r.Kind || got.Prev != st.prev || got.AtRest != st.atRest || got.WentOn != st.went {
			t.Fatalf("step %d: %+v, want prev %q at rest %v went on %v", i, got, st.prev, st.atRest, st.went)
		}
	}
	if !p.Reporting() {
		t.Fatal("not reporting after the agent's reports")
	}
}
