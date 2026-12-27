// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// job is the data of an experimental.job.updated, as OpenCode 2.5.1 sends
// it (testutil/fakeopencode/recordings/subagent.jsonl).
func job(id, kind, session, status string) map[string]any {
	return map[string]any{"info": map[string]any{"id": id, "kind": kind, "sessionID": session, "status": status, "title": "t"}}
}

// OpenCode runs shells and subagents in the background and wakes the session
// when each ends. Its jobs (experimental.job.updated) say what runs: the
// turn's end lists our session's running jobs, and each job's end is the end
// of that work.
func TestTurnEndListsOpenCodeJobs(t *testing.T) {
	m := newMapper(testRoot, testDir, nil)
	var out []provider.Event
	h := func(typ string, data map[string]any) []provider.Event {
		evs := m.Handle(event(t, typ, data))
		out = append(out, evs...)
		return evs
	}
	h(evExecutionStarted, map[string]any{"sessionID": testRoot})
	h(evJobUpdated, job("sh_1", "shell", testRoot, "running"))
	h(evJobUpdated, job("sh_2", "shell", testRoot, "completed"))
	h(evJobUpdated, job("sh_9", "shell", "ses_other", "running"))
	h(evExecutionSucceeded, map[string]any{"sessionID": testRoot})
	end := out[len(out)-1]
	want := []provider.BackgroundTask{{ID: "sh_1", Kind: "shell"}}
	if end.Kind != provider.EvProcessingFinished || !end.BackgroundKnown || !slices.Equal(end.Background, want) {
		t.Fatalf("end of turn %+v, want background %v", end, want)
	}
	got := h(evJobUpdated, job("sh_1", "shell", testRoot, "completed"))
	if len(got) != 1 || got[0].Kind != provider.EvSubagentStopped || got[0].SubagentID != "sh_1" {
		t.Fatalf("the job's end: %+v", got)
	}
	if again := h(evJobUpdated, job("sh_1", "shell", testRoot, "completed")); len(again) != 0 {
		t.Fatalf("a job that ended ends again: %+v", again)
	}
	h(evExecutionStarted, map[string]any{"sessionID": testRoot})
	h(evExecutionSucceeded, map[string]any{"sessionID": testRoot})
	if end := out[len(out)-1]; !end.BackgroundKnown || len(end.Background) != 0 {
		t.Fatalf("the next end of turn lists %v, want none", end.Background)
	}
}
