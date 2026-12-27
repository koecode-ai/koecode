// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/recfile"
)

// want is, per recording, what it must hold, in this order: hooks as
// "hook:<name>", what the engine typed as "input:<action>", stdout lines
// of `claude -p` as "stdout:<type>" (or "<type>:<subtype>") and its exit
// as "exit:<code>".
var want = map[string][]string{
	"text":               {"hook:SessionStart", "input:prompt", "hook:UserPromptSubmit", "hook:Stop"},
	"permission":         {"hook:PreToolUse", "hook:PermissionRequest", "input:answer", "hook:PostToolUse", "hook:Stop"},
	"permission_refused": {"hook:PreToolUse", "hook:PermissionRequest", "input:answer", "hook:Interrupt"},
	"question":           {"hook:PreToolUse", "hook:PermissionRequest", "input:answer", "hook:PostToolUse", "hook:Stop"},
	"mcp":                {"hook:PreToolUse", "hook:PostToolUse", "hook:Stop"},
	"subagent":           {"hook:PreToolUse", "hook:SubagentStart", "hook:SubagentStop", "hook:Stop"},
	"compact":            {"hook:Stop", "input:prompt", "hook:PreCompact", "hook:SessionStart", "hook:PostCompact"},
	"clear":              {"hook:Stop", "input:prompt", "hook:SessionEnd"},
	"cancel":             {"hook:UserPromptSubmit", "input:cancel", "hook:Interrupt"},
	"failed":             {"hook:UserPromptSubmit", "hook:StopFailure"},
	"print_text":         {"stdout:system:init", "stdout:assistant", "stdout:result:success", "exit:0"},
	"print_tool":         {"stdout:system:init", "stdout:assistant", "stdout:user", "stdout:result:success", "exit:0"},
	"print_denied":       {"stdout:system:init", "stdout:assistant", "stdout:system:permission_denied", "stdout:result:success", "exit:0"},
	"print_mcp":          {"stdout:system:init", "stdout:assistant", "stdout:user", "stdout:result:success", "exit:0"},
	"print_failed":       {"stdout:system:init", "stdout:assistant", "stdout:result:success", "exit:1"},
}

// tag is what a line is in want.
func tag(l Line) string {
	switch l.Kind {
	case KindHook:
		return "hook:" + l.Hook
	case KindInput:
		return "input:" + l.Action
	case KindExit:
		return fmt.Sprintf("exit:%d", *l.Code)
	case KindStdout:
		var m struct{ Type, Subtype string }
		_ = json.Unmarshal(l.Stdout, &m)
		if m.Subtype != "" {
			return "stdout:" + m.Type + ":" + m.Subtype
		}
		return "stdout:" + m.Type
	}
	return l.Kind
}

func TestRecordingsHoldTheirLines(t *testing.T) {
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
			t.Errorf("%s: meta %+v, version %s", name, rec.Meta, Version())
		}
		if print := strings.HasPrefix(name, "print_"); print != (rec.Meta.Mode == ModePrint) {
			t.Errorf("%s: mode %q", name, rec.Meta.Mode)
		}
		rest := want[name]
		for _, l := range rec.Lines {
			if len(rest) > 0 && tag(l) == rest[0] {
				rest = rest[1:]
			}
		}
		if len(rest) > 0 {
			t.Errorf("%s: no %v (in this order)", name, rest)
		}
	}
}

// TestRecordingsAreNormalized: every id, time and folder is a
// placeholder, and no placeholder is unknown to Values.
func TestRecordingsAreNormalized(t *testing.T) {
	known := []string{Session, Dir, Projects, Home, Root, Time, HookURL, Tmp, Socket, Slug}
	for _, name := range Names() {
		b, err := File(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range recfile.Unnormalized(b, known...) {
			t.Errorf("%s: %s", name, e)
		}
	}
}
