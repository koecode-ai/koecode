// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"encoding/json"
	"strings"
	"testing"
)

// want is, per recording, the event types it must hold.
var want = map[string][]string{
	"text":                       {"session.execution.started", "session.text.delta", "session.step.ended", "session.execution.succeeded"},
	"tool_completed":             {"session.tool.called", "session.tool.success", "session.execution.succeeded"},
	"tool_error":                 {"session.tool.called", "session.tool.failed", "session.execution.succeeded"},
	"permission":                 {"permission.asked", "permission.replied", "session.tool.success"},
	"permission_reject":          {"permission.asked", "permission.replied", "session.tool.failed", "session.execution.interrupted"},
	"permission_parallel":        {"permission.asked", "permission.replied", "session.tool.success"},
	"permission_parallel_reject": {"permission.asked", "permission.replied", "session.tool.failed", "session.execution.interrupted"},
	"file_edited":                {"permission.asked", "permission.replied", "session.tool.success", "session.step.ended"},
	"question":                   {"form.created", "form.replied", "session.tool.success"},
	"question_reject":            {"form.created", "form.cancelled", "session.tool.failed"},
	"subagent":                   {"session.created", "session.tool.success", "session.execution.succeeded"},
	"compacted":                  {"session.compaction.started", "session.compaction.ended", "session.execution.succeeded"},
	"session_error":              {"session.step.failed", "session.execution.failed"},
	"abort":                      {"session.text.delta", "session.execution.interrupted"},
}

func TestRecordingsHoldTheirEvents(t *testing.T) {
	names := Names()
	if len(names) != len(want) {
		t.Fatalf("recordings %v, want %d", names, len(want))
	}
	for _, name := range names {
		rec, err := Load(name)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Meta.Name != name || rec.Meta.Version != Version() {
			t.Errorf("%s: meta %+v", name, rec.Meta)
		}
		if first := rec.Steps[0].Request; first.Method != "POST" || first.Path != "/api/session" {
			t.Errorf("%s: first step %s %s, want the session's creation", name, first.Method, first.Path)
		}
		seen := map[string]bool{}
		for _, ev := range rec.Events() {
			seen[ev.Type] = true
		}
		for _, w := range want[name] {
			if !seen[w] {
				t.Errorf("%s: no %s", name, w)
			}
		}
	}
}

func TestSubagentIsAChildOfOurSession(t *testing.T) {
	rec, err := Load("subagent")
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range rec.Events() {
		var d struct {
			SessionID string `json:"sessionID"`
			ParentID  string `json:"parentID"`
		}
		_ = json.Unmarshal(ev.Data, &d)
		if ev.Type == "session.created" && d.ParentID == Session && d.SessionID != Session {
			return
		}
	}
	t.Fatal("no child session of " + Session)
}

// The recordings name no machine: only placeholders for its folders.
func TestRecordingsHaveNoMachinePaths(t *testing.T) {
	for _, name := range Names() {
		b, err := files.ReadFile(name + Ext)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"/Users/", "/home/", "/var/folders", "/private/", "/tmp/"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s has %s", name, bad)
			}
		}
	}
}

// TestLookupsAreNotSteps: the GETs of a recording are the answers of its
// steps, not steps: the permission recording is the creation, the prompt
// and the reply, and the permission asked is pending in what the prompt's
// step answers.
func TestLookupsAreNotSteps(t *testing.T) {
	rec, err := Load("permission")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, s := range rec.Steps {
		if s.Request.Method == "GET" {
			t.Errorf("GET %s is a step", s.Request.Path)
		}
		paths = append(paths, s.Request.Method+" "+s.Request.Path)
	}
	if len(rec.Steps) != 3 || !strings.HasSuffix(paths[1], "/prompt") || !strings.Contains(paths[2], "/permission/per_") {
		t.Fatalf("steps %v", paths)
	}
	var pending bool
	for _, l := range rec.Steps[1].Lookups {
		if strings.HasSuffix(l.Path, "/permission") && strings.Contains(string(l.Response), `"action":"shell"`) {
			pending = true
		}
	}
	if !pending {
		t.Fatal("no GET …/permission with the pending shell permission in the prompt's step")
	}
}
