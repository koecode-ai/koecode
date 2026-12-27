// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fakecopilot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var cases = map[string][]string{
	"draft":     {"first", "draft", "oldsecond"},
	"switch":    {"first", "second", "third"},
	"allow":     {"permission.requested", "approved", "Stop"},
	"deny":      {"permission.requested", "cancelled", "abort"},
	"cancel":    {"abort"},
	"interrupt": {"permission.requested", "abort", "permission.completed", "cancelled"},
	"error":     {"session.error", "state=error:app=copilot"},
	"steer":     {"steering"},
	"compact":   {"PreCompact", "session.compaction_start"},
	"clear":     {"SessionEnd", "second"},
	"resume":    {"resume", "second"},
	"sidebar":   {"one", "two", "three"},
	"subagent":  {"subagent.started", "subagent.completed", "SubagentStop"},
	"mcp":       {"koecode-ping", "permission.requested", "approved"},
	"allowed":   {"koecode-ping", "PostToolUse", "Stop"},
}

func TestCopilotRecordings(t *testing.T) {
	for name := range cases {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("recordings", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			check(t, name, b)
		})
	}
}

func check(t *testing.T, name string, b []byte) {
	t.Helper()
	var rec struct {
		Trace   []string
		Reports []string
		Hooks   []map[string]any
		Logs    map[string][]struct {
			Type string
			Data struct {
				Delivery, Content, CopilotVersion string
				Result                            struct{ Kind string }
			}
		}
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	// Older fixtures kept each channel separately. Re-recordings include
	// the terminal controls and HTTP hooks in observation order.
	if len(rec.Trace) > 0 {
		paste, waiting := false, false
		hook := 0
		for _, signal := range rec.Trace {
			switch {
			case signal == "\x1b[?2004h":
				paste = true
			case signal == "\x1b[?2004l":
				paste = false
			case strings.HasPrefix(signal, "\x1b]7501;"):
				if strings.Contains(signal, "state=idle:app=copilot") && !paste {
					t.Error("idle without paste mode")
				}
				for _, state := range []string{"done", "idle", "error"} {
					if strings.Contains(signal, "state="+state+":app=copilot") {
						waiting = false
					}
				}
			default:
				if hook >= len(rec.Hooks) {
					t.Fatal("extra hook in trace")
				}
				h := rec.Hooks[hook]
				hook++
				if id, _ := h["agent_id"].(string); id != "" {
					continue
				}
				switch signal {
				case "Stop":
					if waiting {
						t.Error("two Stops without a boundary")
					}
					waiting = true
				case "SessionEnd", "UserPromptSubmit":
					waiting = false
				}
			}
		}
		if waiting || hook != len(rec.Hooks) {
			t.Fatal("incomplete trace")
		}
	}
	if name == "switch" {
		var ids []string
		for _, h := range rec.Hooks {
			if h["hook_event_name"] == "UserPromptSubmit" {
				id, _ := h["session_id"].(string)
				ids = append(ids, id)
			}
		}
		if len(ids) != 3 || ids[0] == "" || ids[0] != ids[2] || ids[0] == ids[1] {
			t.Fatalf("expected to return to the original session, got %v", ids)
		}
	}
	seen := rec.Reports
	for _, h := range rec.Hooks {
		for _, key := range []string{"hook_event_name", "tool_name", "source", "route"} {
			if v, ok := h[key].(string); ok {
				seen = append(seen, v)
			}
		}
	}
	for _, events := range rec.Logs {
		for _, e := range events {
			d := e.Data
			seen = append(seen, e.Type, d.Content, d.Delivery, d.Result.Kind, d.CopilotVersion)
		}
	}
	for _, want := range append([]string{"state=idle:app=copilot", "UserPromptSubmit", "1.0.128"}, cases[name]...) {
		if !slices.Contains(seen, want) {
			t.Errorf("missing %q", want)
		}
	}
	if name == "allowed" && slices.Contains(seen, "permission.requested") {
		t.Error("allowed tool prompted")
	}
	if (name == "deny" || name == "cancel" || name == "error") && slices.Contains(seen, "Stop") {
		t.Error("unexpected Stop")
	}
	if (name == "resume" && len(rec.Logs) != 1) || ((name == "clear" || name == "sidebar") && len(rec.Logs) != 2) {
		t.Errorf("unexpected conversation count %d", len(rec.Logs))
	}
}
