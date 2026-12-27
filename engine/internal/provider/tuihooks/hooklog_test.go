// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// Agents share one hook server and one log: each hook is read as its
// session's agent, with that agent's own hooks and prompt kinds only. An
// agent's own Info hook is Debug for another, and another's prompt kinds
// do not name its prompts; each line names the agent.
func TestHookLoggerByAgent(t *testing.T) {
	var b bytes.Buffer
	log := slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{Level: slog.LevelInfo}))
	own := HookLog{Info: []string{"Interrupt"}, PromptKind: func(p string) string {
		if strings.HasPrefix(p, "[own]") {
			return "own"
		}
		return ""
	}}
	hook := HookLogger(log, map[string]HookLog{"a": own})
	now := time.Now()
	hook("s1", "a", "Interrupt", []byte(`{}`), now)
	hook("s2", "b", "Interrupt", []byte(`{}`), now)
	hook("s1", "a", "UserPromptSubmit", []byte(`{"prompt":"[own] x"}`), now)
	hook("s2", "b", "UserPromptSubmit", []byte(`{"prompt":"[own] x"}`), now)
	hook("s2", "b", "Stop", []byte(`{}`), now)
	out := b.String()
	for _, want := range []string{
		`session=s1 hook=Interrupt agent=a`,
		`session=s1 hook=UserPromptSubmit prompt_bytes=7 prompt_kind=own agent=a`,
		`session=s2 hook=UserPromptSubmit prompt_bytes=7 prompt_kind=user agent=b`,
		`session=s2 hook=Stop agent=b`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "session=s2 hook=Interrupt") {
		t.Fatalf("another agent's own hook logged at Info:\n%s", out)
	}
}
