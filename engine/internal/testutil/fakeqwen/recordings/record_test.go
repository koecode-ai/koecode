// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build qwen_record

package recordings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	qsm "koecode.ai/engine/internal/testutil/fakeqwen/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
)

// recordedVersion is the Qwen Code version the recordings hold.
const recordedVersion = "0.29.9"

// TestRecord records every scenario with the real CLI against the scripted
// model and writes them next to this file, or in $KOECODE_RECORD_DIR
// (README.md). The CLI is $KOECODE_QWEN_BIN or qwen on the PATH; it must
// be recordedVersion, or $KOECODE_RECORD_QWEN_VERSION. -run '^TestRecord$/^<name>$'
// records one.
func TestRecord(t *testing.T) {
	bin := qsm.Binary(t)
	want := recfile.RecordVersion("qwen", recordedVersion)
	if v := version(t, bin); v != want {
		t.Fatalf("%s is %s, the recordings are of %s: set %s to record another", bin, v, want, recfile.EnvRecordVersion("qwen"))
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			r := newRecorder(t, bin, want, Meta{Name: sc.name, Description: sc.description})
			sc.run(r)
			r.writeRecording()
		})
	}
}

type scenario struct {
	name        string
	description string
	run         func(r *recorder)
}

// The engine's texts the hooks answer with, as the engine would.
const (
	voiceContext = "The user is talking to you by voice: answer briefly."
	inTurnText   = "A message from the user, sent while you work: also say bye."
)

// The arguments of the scenarios' launches: the mode that asks before a
// command, and the engine's MCP server.
var defaultMode = []string{"--approval-mode", "default"}

func (r *recorder) mcpArgs() []string {
	cfg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"koecode": map[string]any{
		"command": r.exe, "args": []string{}, "env": map[string]string{envMCP: "1"},
	}}})
	return []string{"--mcp-config", string(cfg)}
}

var scenarios = []scenario{
	{"text", "A prompt through the input file (submit) whose UserPromptSubmit the recorder answers with additionalContext: the hooks, the reply in the dual output (stream_event, assistant, result), Stop, the OSC reports (no result line: the TUI's dual output writes none), and what the model got. Then /quit: SessionEnd and session_end.",
		func(r *recorder) {
			r.context("UserPromptSubmit", voiceContext)
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			r.turn(r.submit("[text] Say hello."))
			r.screen("end")
			r.quit()
		}},
	{"permission", "run_shell_command asks (default mode): PreToolUse and control_request (can_use_tool) with the same tool_use_id; the recorder allows it from the input file (confirmation_response), control_response, the command runs, PostToolUse, Stop.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			i, id := r.controlRequest(r.submit("[run] Create the marker file."))
			r.settle()
			r.screen("permission")
			r.confirm(id, true)
			r.controlResponse(i, id)
			r.turn(i)
			if !r.exists("koe-marker.txt") {
				r.t.Error("the allowed command did not run")
			}
			r.quit()
		}},
	{"permission_refused", "The same request, refused from the input file (allowed false): control_response, the call's end and the turn's.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			i, id := r.controlRequest(r.submit("[run] Create the marker file."))
			r.settle()
			r.confirm(id, false)
			r.controlResponse(i, id)
			r.report(i, "done")
			r.settle()
			if r.exists("koe-marker.txt") {
				r.t.Error("the refused command ran")
			}
			r.screen("end")
			r.quit()
		}},
	{"permission_terminal", "The same request, answered in the terminal (Enter on its first option, allow once): control_response reports it, the command runs, Stop.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			i, id := r.controlRequest(r.submit("[run] Create the marker file."))
			r.settle()
			r.keys(ActionAnswer, "\r")
			r.controlResponse(i, id)
			r.turn(i)
			if !r.exists("koe-marker.txt") {
				r.t.Error("the allowed command did not run")
			}
			r.quit()
		}},
	{"permission_late", "The same request, answered in the terminal, then from the input file once the terminal's answer is reported: the late answer gets a control_response error.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			i, id := r.controlRequest(r.submit("[run] Create the marker file."))
			r.settle()
			r.keys(ActionAnswer, "\r")
			j := r.controlResponse(i, id)
			late := r.confirm(id, true)
			r.controlResponse(max(j+1, late), id)
			r.turn(i)
			r.quit()
		}},
	{"question", "Qwen's own ask_user_question (not excluded here): how it is announced on the dual output, and what allowed true from the input file answers.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			i, id := r.controlRequest(r.submit("[question] Ask me for a color."))
			r.settle()
			r.screen("question")
			r.confirm(id, true)
			r.controlResponse(i, id)
			r.report(i, "done")
			r.settle()
			r.screen("end")
			r.quit()
		}},
	{"cancel", "A slow answer ([slow], a chunk every 300 ms) the recorder interrupts with one Ctrl+C after three chunks: which of the OSC reports, the dual output's result and the hooks come, and in what order.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			from := r.submit("[slow] Count.")
			for n := 0; n < 3; n++ {
				from, _ = r.waitStream(from+1, "stream_event", func(b map[string]any) bool {
					return recfile.Path(b, "event", "delta", "type") == "text_delta"
				})
			}
			c := r.keys(ActionCancel, "\x03")
			r.waitFor(c, "the turn's end", func(l Line) bool {
				return l.Kind == KindReport && (strings.Contains(l.Report, "state=idle") || strings.Contains(l.Report, "state=done")) ||
					l.Kind == KindHook && (l.Hook == "Stop" || l.Hook == "StopFailure")
			})
			time.Sleep(3 * time.Second)
			r.settle()
			r.screen("end")
			r.quit()
		}},
	{"failed", "The model answers HTTP 400 ([fail]): StopFailure and the OSC reports.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			from := r.submit("[fail] Fail.")
			r.waitHook(from, "StopFailure", nil)
			r.settle()
			r.screen("end")
			r.quit()
		}},
	{"clear", "A text turn, then /clear sent through the input file: SessionEnd and SessionStart with their reasons and the new session_id, and what the dual output says.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			r.turn(r.submit("[text] Say hello."))
			from := r.submit("/clear")
			r.waitHook(from, "SessionStart", func(b map[string]any) bool { return b["source"] == "clear" })
			r.settle()
			r.turn(r.submit("[text] Say hello again."))
			r.screen("end")
			r.quit()
		}},
	{"resume", "A text turn, /quit, and the same conversation again with --resume: SessionStart (resume) with the same session_id, a second turn whose request to the model holds the first.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			r.turn(r.submit("[text] Say hello."))
			r.quit()
			r.openTUI(slices.Concat([]string{"--resume", r.conversation}, defaultMode)...)
			r.turn(r.submit("[text] Say hello again."))
			r.screen("end")
			r.quit()
		}},
	{"mcp", "list_tasks of the engine's MCP server, given with --mcp-config, with --exclude-tools ask_user_question: the tool's name, whether it asks (allowed from the input file if it does), PostToolUse with the server's answer, Stop; the model's tools.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode, r.mcpArgs(), []string{"--exclude-tools", qsm.QuestionTool})...)
			r.allowUntilStop(r.submit("[mcp] List the tasks."))
			if r.mcpCalls() == 0 {
				r.t.Error("the engine's MCP server was not called")
			}
			r.quit()
		}},
	{"mcp_allowed", "The same with --allowed-tools naming the MCP tool: it runs without a control_request.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode, r.mcpArgs(),
				[]string{"--exclude-tools", qsm.QuestionTool, "--allowed-tools", qsm.MCPTool})...)
			asked := r.allowUntilStop(r.submit("[mcp] List the tasks."))
			if asked > 0 {
				r.t.Errorf("--allowed-tools %s: still %d control_request", qsm.MCPTool, asked)
			}
			r.quit()
		}},
	{"subagent", "The agent tool starts a general-purpose subagent ([agent]) whose prompt runs the command ([run]): the agent tool's request, allowed from the input file; SubagentStart; the subagent, in the background, whose tool hooks carry its agent_id and whose command cannot ask (no control_request: it fails); SubagentStop; the main turn's Stop; and the turn its task-notification opens, with no UserPromptSubmit.",
		func(r *recorder) {
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			from := r.submit("[agent] Ask a subagent to create the marker file.")
			stop, _ := r.allowUntil(from, "SubagentStop", func(l Line) bool { return l.Kind == KindHook && l.Hook == "SubagentStop" })
			r.allowUntil(stop, "the main conversation's Stop", isMainStop)
			r.waitHook(from, "PreToolUse", func(b map[string]any) bool { return b["agent_id"] != nil })
			r.quit()
		}},
	{"inturn", "In yolo mode the command runs without asking; the recorder answers its PostToolUse with additionalContext (a message of the user's sent in the middle of the turn): whether the model's next request holds it.",
		func(r *recorder) {
			r.context("PostToolUse", inTurnText)
			r.openTUI(slices.Concat(r.newSession(), []string{"--approval-mode", "yolo"})...)
			r.turn(r.submit("[run] Create the marker file."))
			if !r.modelGot(inTurnText) {
				r.t.Error("the model did not get the in-turn message")
			}
			r.quit()
		}},
	{"acp_load", "A TUI conversation (UserPromptSubmit answered with additionalContext), /quit, then `qwen --acp` loads it (session/load): what it replays, how the hook's context shows, and a prompt over ACP that goes on with it.",
		func(r *recorder) {
			r.context("UserPromptSubmit", voiceContext)
			r.openTUI(slices.Concat(r.newSession(), defaultMode)...)
			r.turn(r.submit("[text] Say hello."))
			r.quit()
			c := r.openACP()
			c.call("session/load", map[string]any{"sessionId": r.conversation, "cwd": r.dir, "mcpServers": []any{}})
			r.settle()
			c.prompt(r.conversation, "[text] Say hello again.")
			r.settle()
			c.close()
			r.settle()
		}},
	{"acp_to_tui", "A conversation made over ACP (session/new, one prompt), then the TUI resumes it with --resume: SessionStart (resume) with its id, and a second turn whose request to the model holds the first.",
		func(r *recorder) {
			c := r.openACP()
			res := c.call("session/new", map[string]any{"cwd": r.dir, "mcpServers": []any{}})
			var s struct {
				SessionID string `json:"sessionId"`
			}
			if err := json.Unmarshal(res, &s); err != nil || s.SessionID == "" {
				r.t.Fatalf("session/new: %s", res)
			}
			r.conversation = s.SessionID
			c.prompt(s.SessionID, "[text] Say hello.")
			r.settle()
			c.close()
			r.settle()
			r.openTUI(slices.Concat([]string{"--resume", r.conversation}, defaultMode)...)
			r.turn(r.submit("[text] Say hello again."))
			r.screen("end")
			r.quit()
		}},
}

// allowUntilStop allows every control_request from the input file until
// the main conversation's Stop after from, and returns how many came.
func (r *recorder) allowUntilStop(from int) int {
	r.t.Helper()
	_, asked := r.allowUntil(from, "the main conversation's Stop", isMainStop)
	return asked
}

// allowUntil allows every control_request from the input file after from
// until a line that done takes, and returns that line's index and how
// many it allowed.
func (r *recorder) allowUntil(from int, desc string, done func(Line) bool) (int, int) {
	r.t.Helper()
	for asked := 0; ; asked++ {
		i := r.waitFor(from, "a control_request or "+desc, func(l Line) bool {
			return done(l) || l.Kind == KindStream && bytes.Contains(l.Data, []byte(`"type":"control_request"`))
		})
		r.mu.Lock()
		l := r.lines[i]
		r.mu.Unlock()
		if done(l) {
			r.settle()
			return i, asked
		}
		var b map[string]any
		_ = json.Unmarshal(l.Data, &b)
		id, _ := b["request_id"].(string)
		time.Sleep(time.Second)
		r.confirm(id, true)
		r.controlResponse(i, id)
		from = i + 1
	}
}

// isMainStop: l is the main conversation's Stop hook.
func isMainStop(l Line) bool {
	if l.Kind != KindHook || l.Hook != "Stop" {
		return false
	}
	var b map[string]any
	_ = json.Unmarshal(l.Body, &b)
	return mainThread(b)
}

// mcpCalls is how many hooks named the engine's MCP tool in PostToolUse.
func (r *recorder) mcpCalls() int {
	n := 0
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		if l.Kind == KindHook && l.Hook == "PostToolUse" && bytes.Contains(l.Body, []byte(qsm.MCPTool)) {
			n++
		}
	}
	return n
}

// modelGot reports whether a request to the model held text.
func (r *recorder) modelGot(text string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		if l.Kind != KindModel {
			continue
		}
		for _, m := range l.Model.Messages {
			for _, p := range m.Parts {
				if strings.Contains(p, text) {
					return true
				}
			}
		}
	}
	return false
}

// rules are what Qwen Code's recordings normalize besides the folders,
// the ids and the timestamps: every number under a key that is a time, a
// duration or a process id is 0; the hash the CLI adds to the project's
// name is Hash, and the recorder's folder as the screen shortens it
// (/private/.../T/qwen-record-…, or with backslashes on Windows) is Root,
// the process group a command ran in is 0, and the day the CLI tells the
// model is Date.
var rules = recfile.Rules{
	Volatile: func(key string) bool {
		k := strings.ToLower(key)
		return strings.HasSuffix(k, "_ms") || strings.HasSuffix(key, "Ms") || slices.Contains([]string{"pid", "timestamp", "duration"}, k)
	},
	Texts: []recfile.Rewrite{
		{RE: regexp.MustCompile(regexp.QuoteMeta(Project) + `-[0-9a-f]{16}`), With: Project + "-" + Hash},
		{RE: regexp.MustCompile(`\S*[/\\]qwen-record-[0-9a-f]{8}`), With: Root},
		{RE: regexp.MustCompile(`Process Group PGID: \d+`), With: "Process Group PGID: 0"},
		{RE: regexp.MustCompile(`Today's date is [A-Za-z]+, [A-Za-z]+ \d{1,2}, \d{4}`), With: "Today's date is " + Date},
	},
}

// toolUseID is an id the CLI gives a tool call (the tool_use_id of its
// hooks).
var toolUseID = regexp.MustCompile(`toolu_\d+_[a-z0-9]+`)

// writeRecording checks the recording and writes it, normalized: it fails
// when the CLI tried to reach anything off this machine, or when the
// recording names the developer's home or account or keeps a value that
// changes from run to run.
func (r *recorder) writeRecording() {
	t := r.t
	r.settle()
	if refused := r.offline.Refused(); len(refused) > 0 {
		t.Fatalf("the CLI tried to reach %q", refused)
	}
	r.mu.Lock()
	lines := slices.Clone(r.lines)
	r.mu.Unlock()
	named := map[string]string{r.conversation: Session, ProjectName(r.dir): Project}
	recfile.AddHost(named)
	n := recfile.NewNormalizer(named, map[string][]string{
		Files:      {r.files},
		Dir:        {r.dir, strings.Replace(r.dir, r.root, r.rawRoot, 1)},
		Home:       {r.home, strings.Replace(r.home, r.root, r.rawRoot, 1)},
		Root:       {r.root, r.rawRoot},
		HookURL:    {r.hookURL},
		ModelURL:   {r.modelURL},
		KoeCodeMCP: {r.exe},
		Install:    {r.install},
	}, rules)
	// The CLI's own ids of tool calls (toolu_<ms>_<random>) are numbered
	// as UUIDs.
	for _, l := range lines {
		b, _ := json.Marshal(l)
		for _, id := range toolUseID.FindAllString(string(b), -1) {
			n.ID(id)
		}
	}
	var out bytes.Buffer
	meta, _ := json.Marshal(r.meta)
	out.Write(append(meta, '\n'))
	var lastReport string
	for _, l := range lines {
		nl, err := normalize(n, l)
		if err != nil {
			t.Fatalf("normalizing %+v: %v", l, err)
		}
		// A report like the one before adds nothing.
		if nl.Kind == KindReport {
			if nl.Report == lastReport {
				continue
			}
			lastReport = nl.Report
		}
		b, err := marshal(nl)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(append(b, '\n'))
	}
	recfile.CheckPrivate(t, out.Bytes())
	if bad := recfile.Unnormalized(out.Bytes(), Placeholders...); len(bad) > 0 {
		t.Errorf("the recording keeps %s", strings.Join(bad, "; "))
	}
	if err := os.WriteFile(recfile.RecordPath(r.meta.Name+Ext), out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d lines, %d model requests", r.meta.Name, len(lines), r.model.Calls())
}

// normalize is l with its placeholders.
func normalize(n *recfile.Normalizer, l Line) (Line, error) {
	var err error
	js := func(raw []byte) []byte {
		if len(raw) == 0 || err != nil {
			return raw
		}
		var out []byte
		out, err = n.JSON(raw)
		return out
	}
	l.Data, l.Body, l.Answer = js(l.Data), js(l.Body), js(l.Answer)
	for i, a := range l.Args {
		l.Args[i] = n.Text(a)
	}
	l.Report = n.Text(l.Report)
	for i, row := range l.Rows {
		l.Rows[i] = n.Text(row)
	}
	if l.Model != nil {
		m := *l.Model
		m.Messages = slices.Clone(m.Messages)
		for i := range m.Messages {
			m.Messages[i].Parts = slices.Clone(m.Messages[i].Parts)
			for j, p := range m.Messages[i].Parts {
				// Cut after its placeholders, so no path is cut.
				m.Messages[i].Parts[j] = cut(n.Text(p))
			}
		}
		l.Model = &m
	}
	if err != nil {
		return l, fmt.Errorf("%w", err)
	}
	return l, nil
}

// cut is s with its middle left out when it is longer than
// MaxModelText: its first and last halves of that, around "…" (what the CLI
// adds to a text goes at one end or the other).
func cut(s string) string {
	if len(s) <= MaxModelText {
		return s
	}
	half := MaxModelText / 2
	return strings.ToValidUTF8(s[:half], "") + "…" + strings.ToValidUTF8(s[len(s)-half:], "")
}

// marshal is l as one JSON line, without HTML escapes.
func marshal(l Line) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(l); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
