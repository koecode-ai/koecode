// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/texttest"
)

func hookEv(t *testing.T, name string, kv ...any) tuihooks.HookEvent {
	t.Helper()
	m := map[string]any{"hook_event_name": name, "session_id": "A"}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	ev, err := tuihooks.ParseHookEvent(b)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func eventKinds(evs []provider.Event) string {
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
	}
	var out []string
	for _, e := range evs {
		out = append(out, names[e.Kind])
	}
	return strings.Join(out, ",")
}

func TestTranslateTurn(t *testing.T) {
	tr := newTranslator(providertest.AbsPath("a"))
	steps := []struct {
		ev   tuihooks.HookEvent
		want string
	}{
		{hookEv(t, "SessionStart", "source", "startup"), "started"},
		{hookEv(t, "UserPromptSubmit", "prompt", "hola"), "procStart,prompt"},
		{hookEv(t, "PreToolUse", "tool_name", "Bash", "tool_use_id", "T1", "tool_input", map[string]any{"command": "ls"}), "tool"},
		{hookEv(t, "PermissionRequest", "tool_name", "Bash", "tool_input", map[string]any{"command": "ls"}, "permission_suggestions", []any{map[string]any{"x": 1}}), "perm"},
		{hookEv(t, "PostToolUse", "tool_name", "Bash", "tool_use_id", "T1"), "toolEnd"},
		{hookEv(t, "PreToolUse", "tool_name", "Edit", "tool_use_id", "T2", "tool_input", map[string]any{"file_path": providertest.AbsPath("a", "b.go")}), "tool"},
		{hookEv(t, "PostToolUse", "tool_name", "Edit", "tool_use_id", "T2", "tool_input", map[string]any{"file_path": providertest.AbsPath("a", "b.go")},
			"tool_response", map[string]any{"structuredPatch": []any{map[string]any{"oldStart": 1, "oldLines": 1, "newStart": 1, "newLines": 2, "lines": []string{"-a", "+b", "+c"}}}}), "toolEnd,files"},
		{hookEv(t, "Stop"), "procEnd"},
		// A background subagent's tool after the turn is a tool of its
		// own (SubagentID): the session keeps it out of the main turn.
		{hookEv(t, "PreToolUse", "tool_name", "Bash", "agent_id", "sub1"), "tool"},
		// A tool with no prompt before is only a tool: the session decides
		// that it opens a turn.
		{hookEv(t, "PreToolUse", "tool_name", "Read"), "tool"},
		{hookEv(t, "PreCompact"), "compact"},
		{hookEv(t, "PostCompact"), "compactEnd"},
		// A subagent's compaction is not the main thread's.
		{hookEv(t, "PreCompact", "agent_id", "sub1"), "hook"},
		// A Stop after a PreCompact ends the turn (TestStopAfterLostCompaction).
		{hookEv(t, "PreCompact"), "compact"},
		{hookEv(t, "Stop"), "procEnd"},
		// A late PostCompact goes to the state machine, which ignores it
		// out of a compaction.
		{hookEv(t, "PostCompact"), "compactEnd"},
		{hookEv(t, "PostCompact", "agent_id", "sub1"), "hook"},
		{hookEv(t, "UserPromptSubmit", "prompt", "[KoeCode] hecho"), "background,procStart,peer"},
		{hookEv(t, "StopFailure", "last_assistant_message", "API error"), "response,procEnd"},
		{hookEv(t, "SubagentStart", "agent_id", "s1", "agent_type", "Explore"), "sub"},
		{hookEv(t, "SubagentStop", "agent_id", "s1"), "subEnd"},
		{hookEv(t, "SubagentStart", "agent_id", "s2"), "sub"},
		{hookEv(t, "SubagentStop", "agent_id", "s2"), "subEnd"},
		{hookEv(t, "SessionEnd", "reason", "exit"), "ended"},
	}
	for i, st := range steps {
		got := tr.Translate(st.ev)
		if k := eventKinds(got); k != st.want {
			t.Fatalf("step %d %s: got %s, want %s", i, st.ev.HookEventName, k, st.want)
		}
		for _, e := range got {
			if e.HookName != st.ev.HookEventName {
				t.Fatalf("step %d: event without its hook name", i)
			}
		}
		switch i {
		case 3:
			p := got[0]
			// The hook names no tool call: the session pairs it
			// (tuihooks.Requests).
			if p.ToolUseID != "" || !p.AllowAlways || p.Permission.Text != "Run: ls" {
				t.Fatalf("permission = %+v", p)
			}
		case 6:
			f := got[1].Files
			if len(f) != 1 || f[0].Path != "b.go" || f[0].Additions != 2 || f[0].Deletions != 1 || got[0].Diff == nil {
				t.Fatalf("files = %+v diff = %+v", f, got[0].Diff)
			}
		}
	}
}

// A SessionEnd of a /clear or an in-process /resume ends the conversation
// to restart in the same process (its SessionStart follows): the event says
// so, and the session does not stop. Any other reason is the end.
func TestSessionEndOfAnInPlaceRestart(t *testing.T) {
	tr := newTranslator(providertest.AbsPath("a"))
	for reason, restart := range map[string]bool{"clear": true, "resume": true, "exit": false, "logout": false, "prompt_input_exit": false, "other": false, "": false} {
		evs := tr.Translate(hookEv(t, "SessionEnd", "reason", reason))
		if len(evs) != 1 || evs[0].Kind != provider.EvEnded || evs[0].Reason != reason || evs[0].Restart != restart {
			t.Errorf("SessionEnd %q: %+v, want one EvEnded with restart %v", reason, evs, restart)
		}
	}
}

func TestTranslateQuestion(t *testing.T) {
	tr := newTranslator("")
	got := tr.Translate(hookEv(t, "PermissionRequest", "tool_name", "AskUserQuestion", "tool_input", map[string]any{
		"questions": []any{
			map[string]any{"question": "¿Color?", "header": "Color", "options": []any{map[string]any{"label": "Rojo"}, map[string]any{"label": "Azul"}}},
			map[string]any{"question": "sin opciones", "options": []any{}},
		},
	}))
	q := got[0].Question
	if q == nil || len(q.Questions) != 1 || len(q.Questions[0].Options) != 2 || q.Questions[0].Options[1].Label != "Azul" {
		t.Fatalf("question = %+v", q)
	}
}

// A permission prompt is a Text with a permission_* code and its argument
// (the command, the file's name), never a sentence in one language; the
// CLI's own message travels as permission_message.
func TestPermissionMessageText(t *testing.T) {
	cases := []struct {
		tool, input, message string
		code, arg, value     string
		text                 string
	}{
		{"Bash", `{"command":"rm -rf build/"}`, "", "permission_run", "command", "rm -rf build/", "Run: rm -rf build/"},
		{"Bash", `{}`, "", "permission_run_bash", "", "", "Run bash command"},
		{"Write", `{"file_path":"/p/notes.md"}`, "", "permission_write", "file", "notes.md", "Write: notes.md"},
		{"Write", `{}`, "", "permission_write_file", "", "", "Write file"},
		{"Edit", `{"file_path":"/p/main.go"}`, "", "permission_edit", "file", "main.go", "Edit: main.go"},
		{"Edit", `{}`, "", "permission_edit_file", "", "", "Edit file"},
		{"WebFetch", `{"url":"x"}`, "", "permission_required", "tool", "WebFetch", "Permission required for WebFetch"},
		{"Bash", ``, "", "permission_required", "tool", "Bash", "Permission required for Bash"},
		{"Bash", `{"command":"ls"}`, "Claude needs your permission to use Bash", "permission_message", "message",
			"Claude needs your permission to use Bash", "Claude needs your permission to use Bash"},
	}
	for _, c := range cases {
		got := permissionMessage(c.tool, json.RawMessage(c.input), c.message)
		if got.Code != c.code || got.Text != c.text {
			t.Errorf("%s %s: %+v, want %s %q", c.tool, c.input, got, c.code, c.text)
			continue
		}
		if c.arg == "" {
			if len(got.Args) != 0 {
				t.Errorf("%s %s: args %v", c.tool, c.input, got.Args)
			}
			continue
		}
		if v, ok := texttest.String(got, c.arg); !ok || v != c.value {
			t.Errorf("%s %s: %s = %q", c.tool, c.input, c.arg, v)
		}
	}
	// A long command is whole: the user approves all of it.
	long := strings.Repeat("x", 150)
	got := permissionMessage("Bash", json.RawMessage(`{"command":"`+long+`"}`), "")
	if v, _ := texttest.String(got, "command"); v != long {
		t.Errorf("long command %q", v)
	}
}

// A hook's events depend only on the hook: after any
// earlier sequence (a turn, a compaction, a subagent, a session start or
// end, a Stop or none) the same hook gives the same kinds with the same
// payload, time and generated ids aside. The translator keeps no turn and
// no tool call: the session pairs a permission with its call
// (tuihooks.Requests).
func TestHookGivesTheSameEventsAfterAnySequence(t *testing.T) {
	prefixes := map[string][]tuihooks.HookEvent{
		"none":            nil,
		"turn":            {{HookEventName: "UserPromptSubmit", Prompt: "hola"}, {HookEventName: "PreToolUse", ToolName: "Read", ToolUseID: "p1"}},
		"ended turn":      {{HookEventName: "UserPromptSubmit", Prompt: "hola"}, {HookEventName: "Stop"}},
		"compacting":      {{HookEventName: "UserPromptSubmit", Prompt: "hola"}, {HookEventName: "PreCompact"}},
		"compact start":   {{HookEventName: "PreCompact"}, {HookEventName: "SessionStart", Source: "compact"}},
		"subagent":        {{HookEventName: "SubagentStart", AgentID: "sa", AgentType: "Explore"}, {HookEventName: "PreToolUse", ToolName: "Bash", AgentID: "sa", ToolUseID: "s1"}},
		"permission":      {{HookEventName: "PermissionRequest", ToolName: "Bash"}},
		"session ended":   {{HookEventName: "SessionEnd", Reason: "clear"}, {HookEventName: "SessionStart", Source: "clear"}},
		"injected prompt": {{HookEventName: "UserPromptSubmit", Prompt: "[KoeCode] hecho"}},
	}
	hooks := []tuihooks.HookEvent{
		{HookEventName: "UserPromptSubmit", Prompt: "otra cosa"},
		{HookEventName: "UserPromptSubmit", Prompt: "[KoeCode] aviso"},
		{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "t1", ToolInput: []byte(`{"command":"ls"}`)},
		{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "t2", AgentID: "sb"},
		{HookEventName: "PermissionRequest", ToolName: "Bash", AgentID: "sb"},
		{HookEventName: "Stop"},
		{HookEventName: "StopFailure", LastAssistantMessage: "API error"},
		{HookEventName: "PreCompact"},
		{HookEventName: "PostCompact"},
		{HookEventName: "SessionStart", Source: "compact"},
		{HookEventName: "SubagentStop", AgentID: "sa"},
	}
	// comparable is an event with its time and generated ids left out.
	comparable := func(evs []provider.Event) []provider.Event {
		out := make([]provider.Event, len(evs))
		for i, e := range evs {
			e.Time = time.Time{}
			if e.Kind == provider.EvPeerMessage {
				e.ID = ""
			}
			out[i] = e
		}
		return out
	}
	for _, h := range hooks {
		want := comparable(newTranslator("").Translate(h))
		for name, prefix := range prefixes {
			tr := newTranslator("")
			for _, p := range prefix {
				tr.Translate(p)
			}
			if got := comparable(tr.Translate(h)); !reflect.DeepEqual(got, want) {
				t.Errorf("%s after %s: %s %+v, want %s %+v", h.HookEventName, name, eventKinds(got), got, eventKinds(want), want)
			}
		}
	}
}

// A prompt cancelled while it was typed, before its UserPromptSubmit: the
// CLI may still run it, and its hook may come any time later. The translator
// maps it as any other. Its EvProcessingStarted names the prompt, by its
// client id and text, so the session matches the late hook to the cancelled
// turn record, which it does not reopen, with no clock.
func TestLateHookOfADiscardedPrompt(t *testing.T) {
	tr := newTranslator("")
	ev := tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "trabajo largo"}
	ev.MessageID = "m1"
	evs := tr.Translate(ev)
	if k := eventKinds(evs); k != "procStart,prompt" {
		t.Fatalf("late hook = %s", k)
	}
	if evs[0].MessageID != "m1" || evs[0].Text != "trabajo largo" || evs[1].MessageID != "m1" || evs[1].Text != "trabajo largo" {
		t.Fatalf("the hook's start does not name its prompt: %+v", evs)
	}
	// A prompt typed in the terminal has no client id: its text names it.
	evs = tr.Translate(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "\n<pasted_content id=\"0a0b\">\nhola\n</pasted_content id=\"0a0b\">\n"})
	if evs[0].MessageID != "" || evs[0].Text != "hola" {
		t.Fatalf("start of a prompt with no id = %+v", evs[0])
	}
}

// A prompt after a compaction whose PostCompact never came: the hook only
// starts its turn. The translator no longer closes the «lost» compaction
// (it had a compaction of its own to resync); the Stop that ended the
// turn already ended it in the session's state machine, and a compaction
// still open there ends with the turn's next step.
func TestPromptEndsALostCompaction(t *testing.T) {
	tr := newTranslator("")
	for _, st := range []struct {
		ev   tuihooks.HookEvent
		want string
	}{
		{tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "hola"}, "procStart,prompt"},
		{tuihooks.HookEvent{HookEventName: "PreCompact"}, "compact"},
		{tuihooks.HookEvent{HookEventName: "Stop"}, "procEnd"},
		{tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "otra"}, "procStart,prompt"},
		{tuihooks.HookEvent{HookEventName: "PostCompact"}, "compactEnd"},
	} {
		if got := eventKinds(tr.Translate(st.ev)); got != st.want {
			t.Fatalf("%s: %s, want %s", st.ev.HookEventName, got, st.want)
		}
	}
}

// A subagent's permission request carries its id; the main thread's has
// none. Neither opens anything in the translator: the
// session keeps a subagent's out of the main turn.
func TestSubagentPermissionCarriesItsID(t *testing.T) {
	tr := newTranslator("")
	sub := tr.Translate(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash", AgentID: "sa"})
	if len(sub) != 1 || sub[0].Kind != provider.EvPermissionRequested || sub[0].SubagentID != "sa" {
		t.Fatalf("subagent's permission = %+v", sub)
	}
	main := tr.Translate(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash"})
	if len(main) != 1 || main[0].SubagentID != "" {
		t.Fatalf("main thread's permission = %+v", main)
	}
}

// files_modified paths are relative to the session's folder, as the
// contract says and Codex and OpenCode send them; a file outside the folder
// keeps its absolute path.
func TestModifiedFilesRelativeToTheFolder(t *testing.T) {
	path := providertest.AbsPath
	input := func(key, path string) string {
		b, _ := json.Marshal(map[string]string{key: path})
		return string(b)
	}
	cases := []struct{ tool, input, want string }{
		{"Edit", input("file_path", path("p", "src", "main.go")), "src/main.go"},
		{"NotebookEdit", input("notebook_path", path("p", "n.ipynb")), "n.ipynb"},
		{"Write", input("file_path", path("elsewhere", "x.go")), path("elsewhere", "x.go")},
		{"Write", input("file_path", path("p2", "x.go")), path("p2", "x.go")},
	}
	for _, c := range cases {
		f := modifiedFiles(path("p"), c.tool, json.RawMessage(c.input), nil)
		if len(f) != 1 || f[0].Path != c.want {
			t.Errorf("%s %s: files = %+v, want path %q", c.tool, c.input, f, c.want)
		}
	}
}

// The hooks of a session left «working» for good (engine.log, 21 Nov
// 2026): a background turn, an automatic PreCompact whose summary was
// written in the background (no PostCompact) while the turn went on with
// a tool, its Stop, and the summarizer's SubagentStop a minute later. The
// Stop ends the turn (it was dropped as one during a compaction), and the
// subagent's end opens nothing.
func TestStopAfterLostCompaction(t *testing.T) {
	s := newHookTestSession(t)
	defer s.Close()
	hook := func(name string, kv ...any) {
		ev := hookEv(t, name, kv...)
		ev.Raw = []byte(`{"hook_event_name":"` + name + `"}`)
		s.OnHook(ev)
	}
	hook("UserPromptSubmit", "prompt", "[KoeCode] step stopped")
	hook("PreToolUse", "tool_name", "mcp__koecode__answer_step", "tool_use_id", "T1")
	hook("PreToolUse", "tool_name", "mcp__koecode__answer_step", "tool_use_id", "T2")
	hook("PreCompact", "trigger", "auto")
	hook("PreToolUse", "tool_name", "ToolSearch", "tool_use_id", "T3")
	hook("Stop")
	hook("SubagentStop", "agent_id", "a8a8416702390aa23")

	got := emitted(t, s)
	want := "background,procStart,peer,tool,tool,compact,tool,procEnd,subEnd"
	if k := eventKinds(got); k != want {
		t.Fatalf("events = %s, want %s", k, want)
	}
}
