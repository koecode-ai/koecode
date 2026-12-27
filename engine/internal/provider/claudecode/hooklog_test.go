// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/tuihooks"
)

// The hooks that shape a turn go at Info with what tells a turn apart, never the
// prompt's text; the rest only at Debug.
func TestHookLogger(t *testing.T) {
	var b bytes.Buffer
	log := slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{Level: slog.LevelInfo}))
	hook := tuihooks.HookLogger(log, map[string]tuihooks.HookLog{"claude_code": HookLog})
	now := time.Now()
	hook("s1", "claude_code", "UserPromptSubmit", []byte(`{"prompt":"[KoeCode] Changes since 00:28: secreto"}`), now)
	hook("s1", "claude_code", "UserPromptSubmit", []byte(`{"prompt":"<cross-session-message from=\"x\">hola</cross-session-message>"}`), now)
	hook("s1", "claude_code", "PreToolUse", []byte(`{"tool_name":"Bash","tool_use_id":"t1","agent_id":"sa","tool_input":{"command":"ls secreto"}}`), now)
	hook("s1", "claude_code", "Stop", []byte(`{"stop_hook_active":true,"last_assistant_message":"secreto"}`), now)
	hook("s1", "claude_code", "PostToolUse", []byte(`{"tool_name":"Bash"}`), now)
	hook("s1", "claude_code", "PreCompact", []byte(`{"trigger":"auto","custom_instructions":"secreto"}`), now)
	hook("s1", "claude_code", "SessionStart", []byte(`{"source":"compact"}`), now)
	hook("s1", "claude_code", "SubagentStop", []byte(`{"agent_id":"a1","agent_type":"Explore","last_assistant_message":"secreto"}`), now)
	out := b.String()
	for _, want := range []string{
		`msg=hook session=s1 hook=UserPromptSubmit prompt_bytes=38 prompt_kind=koecode`,
		`hook=UserPromptSubmit prompt_bytes=60 prompt_kind=peer`,
		`hook=PreToolUse agent_id=sa tool=Bash tool_use_id=t1`,
		`hook=Stop stop_hook_active=true`,
		`hook=PreCompact trigger=auto`,
		`hook=SessionStart source=compact`,
		`hook=SubagentStop agent_id=a1 agent_type=Explore`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secreto") || strings.Contains(out, "PostToolUse") {
		t.Fatalf("logged a body or a Debug hook:\n%s", out)
	}
	if promptKind("hola") != "" {
		t.Fatal("a typed prompt is the user's")
	}
}
