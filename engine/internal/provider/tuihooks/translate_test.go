// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// kinds names the events' kinds, "hook" for a bare hook event.
func kinds(evs []provider.Event) string {
	names := map[provider.EventKind]string{
		0: "hook", provider.EvStarted: "started", provider.EvEnded: "ended",
		provider.EvPromptSubmitted: "prompt", provider.EvProcessingStarted: "procStart",
		provider.EvProcessingFinished: "procEnd", provider.EvToolStarted: "tool",
		provider.EvToolFinished: "toolEnd", provider.EvPermissionRequested: "perm",
		provider.EvPermissionDenied: "denied", provider.EvCompactingStarted: "compact",
		provider.EvCompactingFinished: "compactEnd", provider.EvSubagentStarted: "sub",
		provider.EvSubagentStopped: "subEnd", provider.EvResponse: "response",
		provider.EvBackgroundTurnStarted: "background", provider.EvFilesModified: "files",
		provider.EvPeerMessage: "peer", provider.EvNotification: "note",
		provider.EvTurnInterrupted: "interrupted",
	}
	var out []string
	for _, e := range evs {
		out = append(out, names[e.Kind])
	}
	return strings.Join(out, ",")
}

// An agent that gives no values of its own: its hooks are read by their
// common fields. The prompt is the person's, a request's text is the
// agent's message or that the tool needs permission, no change is read
// from a tool's result, no SessionEnd restarts in place, and a failure
// has no external cause. A hook of a name the translator does not map is
// a bare event. A Notification is only a note, whatever its type: an
// agent may say it is idle in the middle of a turn (Qwen Code's
// idle_prompt).
func TestTranslateWithNoAgentValues(t *testing.T) {
	tr := &Translator{}
	steps := []struct {
		ev   HookEvent
		want string
	}{
		{HookEvent{HookEventName: "SessionStart", Source: "startup"}, "started"},
		{HookEvent{HookEventName: "UserPromptSubmit", Prompt: "[KoeCode] hola"}, "procStart,prompt"},
		{HookEvent{HookEventName: "PreToolUse", ToolName: "edit", ToolUseID: "T1"}, "tool"},
		{HookEvent{HookEventName: "PermissionRequest", ToolName: "edit"}, "perm"},
		{HookEvent{HookEventName: "PermissionRequest", ToolName: "edit", Message: "¿Editar?"}, "perm"},
		{HookEvent{HookEventName: "Notification", NotificationType: "idle_prompt"}, "note"},
		{HookEvent{HookEventName: "PostToolUse", ToolName: "edit", ToolUseID: "T1", ToolInput: json.RawMessage(`{"file_path":"/a/b"}`)}, "toolEnd"},
		{HookEvent{HookEventName: "StopFailure", Error: "rate_limit"}, "procEnd"},
		{HookEvent{HookEventName: "Interrupt"}, "hook"},
		{HookEvent{HookEventName: "MessageDisplay"}, "hook"},
		{HookEvent{HookEventName: "SessionEnd", Reason: "clear"}, "ended"},
	}
	for i, st := range steps {
		got := tr.Translate(st.ev)
		if k := kinds(got); k != st.want {
			t.Fatalf("step %d %s: got %s, want %s", i, st.ev.HookEventName, k, st.want)
		}
		e := got[0]
		switch i {
		case 1:
			if got[1].Text != "[KoeCode] hola" {
				t.Fatalf("prompt = %+v", got[1])
			}
		case 3:
			if e.Permission.Code != "permission_required" || e.Question != nil || e.AllowAlways {
				t.Fatalf("permission = %+v", e)
			}
		case 4:
			if e.Permission.Code != "permission_message" || e.Permission.Text != "¿Editar?" {
				t.Fatalf("permission = %+v", e.Permission)
			}
		case 5:
			if e.Source != "idle_prompt" {
				t.Fatalf("notification = %+v", e)
			}
		case 6:
			if e.Diff != nil {
				t.Fatalf("diff = %+v", e.Diff)
			}
		case 7:
			if e.Failure != "rate_limit" || e.External != "" {
				t.Fatalf("failure = %q cause %q", e.Failure, e.External)
			}
		case 10:
			if e.Restart || e.Reason != "clear" {
				t.Fatalf("end = %+v", e)
			}
		}
	}
}

// The agent's values read its hooks: its prompts (a message shown as a
// peer's, one its channel shows, the person's), its requests' text and
// questions, its tools' changes, its in-place restarts and its failures'
// causes. Only the names the translator does not map reach its extension.
func TestTranslateWithTheAgentsValues(t *testing.T) {
	var extended []string
	tr := &Translator{Cwd: "/p", RestartEnds: []string{"clear"}, Translation: Translation{
		FailureCauses: map[string]provider.ExternalCause{"rate_limit": provider.ExternalUsageLimit},
		Prompt: func(prompt string) Prompt {
			switch {
			case strings.HasPrefix(prompt, "peer:"):
				return Prompt{Text: prompt, Background: true, Peer: &PeerPrompt{Kind: koewire.ChatPeerKindSession, Body: prompt[5:], From: "otra"}}
			case strings.HasPrefix(prompt, "channel:"):
				return Prompt{Text: prompt, Background: true}
			}
			return Prompt{Text: strings.TrimSpace(prompt)}
		},
		Permission: func(tool string, _ json.RawMessage, _ string) koewire.Text {
			return koewire.Text{Code: "mine", Text: tool}
		},
		Question: func(tool string, _ json.RawMessage) *koewire.Question {
			if tool != "ask" {
				return nil
			}
			return &koewire.Question{}
		},
		Diff: func(_, tool string, _, _ json.RawMessage) *koewire.Diff { return &koewire.Diff{FilePath: tool} },
		Files: func(cwd, tool string, _ json.RawMessage, d *koewire.Diff) []koewire.FileChange {
			return []koewire.FileChange{{Path: cwd + "/" + d.FilePath}}
		},
		OwnHooks: func(ev HookEvent, mk MakeEvent) []provider.Event {
			extended = append(extended, ev.HookEventName)
			if ev.HookEventName == "Interrupt" {
				return []provider.Event{mk(provider.EvTurnInterrupted)}
			}
			return nil
		},
	}}
	steps := []struct {
		ev   HookEvent
		want string
	}{
		{HookEvent{HookEventName: "UserPromptSubmit", Prompt: " hola "}, "procStart,prompt"},
		{HookEvent{HookEventName: "UserPromptSubmit", Prompt: "peer:hecho"}, "background,procStart,peer"},
		{HookEvent{HookEventName: "UserPromptSubmit", Prompt: "channel:aviso"}, "background,procStart"},
		{HookEvent{HookEventName: "PermissionRequest", ToolName: "ask"}, "perm"},
		{HookEvent{HookEventName: "PostToolUse", ToolName: "edit"}, "toolEnd,files"},
		{HookEvent{HookEventName: "PostToolUse", ToolName: "edit", AgentID: "sub"}, "toolEnd"},
		{HookEvent{HookEventName: "PostToolUseFailure", ToolName: "edit"}, "toolEnd"},
		{HookEvent{HookEventName: "StopFailure", Error: "rate_limit", LastAssistantMessage: "límite"}, "response,procEnd"},
		{HookEvent{HookEventName: "SessionEnd", Reason: "clear"}, "ended"},
		{HookEvent{HookEventName: "SessionEnd", Reason: "resume"}, "ended"},
		{HookEvent{HookEventName: "Interrupt"}, "interrupted"},
		{HookEvent{HookEventName: "MessageDisplay"}, "hook"},
		{HookEvent{HookEventName: "Stop"}, "procEnd"},
	}
	for i, st := range steps {
		got := tr.Translate(st.ev)
		if k := kinds(got); k != st.want {
			t.Fatalf("step %d %s: got %s, want %s", i, st.ev.HookEventName, k, st.want)
		}
		switch i {
		case 0:
			if got[1].Text != "hola" || got[0].Text != "hola" {
				t.Fatalf("prompt = %+v", got)
			}
		case 1:
			p := got[2]
			if p.Text != "hecho" || p.Source != "otra" || p.PeerKind != koewire.ChatPeerKindSession || p.ID == "" {
				t.Fatalf("peer = %+v", p)
			}
		case 3:
			if got[0].Permission.Code != "mine" || got[0].Question == nil {
				t.Fatalf("permission = %+v", got[0])
			}
		case 4:
			if got[0].Diff == nil || got[1].Files[0].Path != "/p/edit" {
				t.Fatalf("change = %+v %+v", got[0].Diff, got[1].Files)
			}
		case 7:
			if got[1].External != provider.ExternalUsageLimit {
				t.Fatalf("cause = %q", got[1].External)
			}
		case 8, 9:
			if want := i == 8; got[0].Restart != want {
				t.Fatalf("SessionEnd %s: restart %v", st.ev.Reason, got[0].Restart)
			}
		}
	}
	if !slices.Equal(extended, []string{"Interrupt", "MessageDisplay"}) {
		t.Fatalf("the extension got %v", extended)
	}
}

// Hook bodies Qwen Code 0.29.9 sent (fakeqwen/recordings: permission and
// subagent) read with no values of the agent's: a tool's start and end,
// and a subagent's tool, which carries its agent_id.
func TestTranslateRecordedHooks(t *testing.T) {
	tr := &Translator{}
	pre := tr.Translate(parsedHook(t, recordedPreToolUse))
	post := tr.Translate(parsedHook(t, recordedPostToolUse))
	sub := tr.Translate(parsedHook(t, recordedSubagentPreToolUse))
	if kinds(pre) != "tool" || pre[0].Tool != "run_shell_command" || pre[0].ToolUseID != "8d2e5a77-1b0c-4f3e-a6d9-5c4b3a2f1e00" {
		t.Fatalf("PreToolUse = %+v", pre)
	}
	if kinds(post) != "toolEnd" || !post[0].Success || post[0].ToolUseID != pre[0].ToolUseID {
		t.Fatalf("PostToolUse = %+v", post)
	}
	if kinds(sub) != "tool" || sub[0].SubagentID != "general-purpose-call_2_0" {
		t.Fatalf("subagent's PreToolUse = %+v", sub)
	}
	for _, e := range slices.Concat(pre, post, sub) {
		if e.AgentSessionID != "3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10" || len(e.Raw) == 0 {
			t.Fatalf("event without its session or body: %+v", e)
		}
	}
}
