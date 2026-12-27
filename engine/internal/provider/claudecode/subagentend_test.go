// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"koecode.ai/engine/internal/provider"
)

// A subagent ends even when its SubagentStop never comes. The recordings (CLI
// 2.1.330) show that the CLI runs every Agent call in the background: the
// call's PostToolUse comes at launch (status async_launched, naming the
// agentId), so it is not the subagent's end. The subagent's own end is the
// transcript's <task-notification> that names it (task-id), written when it
// stops. Replayed with every SubagentStop hook left out, each recording
// still ends the subagent, once, from that notification.
func TestRecordedSubagentEndsWithoutSubagentStop(t *testing.T) {
	for _, name := range []string{"subagent", "subagent-done"} {
		t.Run(name, func(t *testing.T) {
			r := replayInterrupt(t, name, "SubagentStop")
			id := r.hook(t, "SubagentStart", "agent_id")["agent_id"]
			launch := r.hook(t, "PostToolUse", "tool_response")
			resp, _ := launch["tool_response"].(map[string]any)
			if launch["tool_name"] != "Agent" || resp["status"] != "async_launched" || resp["agentId"] != id {
				t.Fatalf("the Agent call's result is not the launch of %v: %v", id, resp)
			}
			stops := ofKind(r.all(), provider.EvSubagentStopped)
			if len(stops) != 1 || stops[0].SubagentID != id {
				t.Fatalf("subagent ends %+v, want one for %v", stops, id)
			}
		})
	}
}

// The <task-notification> of a subagent is read as its end whether it is
// written as a main-thread line (the session idle) or queued for the
// running turn; a line that only quotes the tag further down is no
// notification.
func TestTaskNotificationEndsItsTask(t *testing.T) {
	const notification = `<task-notification>\n<task-id>a1b2</task-id>\n<status>completed</status>\n</task-notification>`
	for name, line := range map[string]string{
		"idle":   `{"type":"user","uuid":"u1","isSidechain":false,"message":{"role":"user","content":"` + notification + `"}}`,
		"queued": `{"type":"attachment","uuid":"u2","isSidechain":false,"attachment":{"type":"queued_command","commandMode":"task-notification","prompt":"` + notification + `"}}`,
	} {
		var ended []string
		for _, te := range ParseTranscriptLine([]byte(line), time.Time{}) {
			if te.Kind == TranscriptTaskEnded {
				ended = append(ended, te.ID)
			}
		}
		if len(ended) != 1 || ended[0] != "a1b2" {
			t.Errorf("%s: tasks ended %v, want [a1b2]", name, ended)
		}
	}
	quoted := `{"type":"user","uuid":"u3","isSidechain":false,"message":{"role":"user","content":"what is ` + notification + `?"}}`
	for _, te := range ParseTranscriptLine([]byte(quoted), time.Time{}) {
		if te.Kind == TranscriptTaskEnded {
			t.Fatalf("a quoted notification ended %s", te.ID)
		}
	}
	// A subagent's own lines never end anything of the main thread.
	side := `{"type":"user","uuid":"u4","isSidechain":true,"message":{"role":"user","content":"` + notification + `"}}`
	if evs := ParseTranscriptLine([]byte(side), time.Time{}); len(evs) != 0 {
		t.Fatalf("a sidechain notification gave %+v", evs)
	}
}

func TestClosingWhileTranscriptEndsSubagent(t *testing.T) {
	s := newReplyTestSession(t)
	path := filepath.Join(t.TempDir(), "conversation.jsonl")
	synctest.Test(t, func(t *testing.T) {
		reading := make(chan struct{})
		resume := make(chan bool)
		s.watcher = WatchTranscript(path, DefaultTranscriptPoll, func(te TranscriptEvent) {
			if te.Kind != TranscriptTaskEnded {
				return
			}
			close(reading)
			if <-resume {
				s.onTranscript(te)
			}
		})
		s.watchSubagent("b1", path)
		appendFile(t, path, taskNotificationLine+"\n")
		<-reading
		go s.Closing()
		// Closing can only finish once this reader returns.
		synctest.Wait()
		// Check before resuming so a regression fails instead of hanging
		// in stopSubagentWatch.
		if !s.wmu.TryLock() {
			resume <- false
			t.Fatal("Closing held wmu while waiting for the transcript reader")
		}
		if !s.closed || s.watcher != nil {
			t.Error("Closing did not detach the watcher and prevent replacements")
		}
		s.wmu.Unlock()
		resume <- true
	})
}
