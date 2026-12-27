// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	fsm "koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/wire/koewire"
)

const testRoot = "ses_root"

// workDir and testDir, its project, are the made-up folders of these tests.
var (
	workDir = providertest.AbsPath("work")
	testDir = filepath.Join(workDir, "proj")
)

// replayed is a recording's events as the mapper turns them out, step by
// step: the provider events of each recorded request.
type replayed struct {
	rec   *recordings.Recording
	steps [][]provider.Event
	// diffs counts the mapper's GET /api/session/:id/diff calls.
	diffs int
}

// replayRecording feeds every event of a recording, its placeholders
// filled, to a mapper following the recorded session.
func replayRecording(t *testing.T, name string) *replayed {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	rep := recordings.Replacer(testRoot, testDir, "/tmp/root", "/home/u")
	r := &replayed{rec: rec}
	// The session's diff, as the recorder read it at the end.
	var diff struct{ Data []fileDiff }
	for _, step := range rec.Steps {
		for _, l := range step.Lookups {
			if strings.HasSuffix(l.Path, "/diff") {
				_ = json.Unmarshal([]byte(rep.Replace(string(l.Response))), &diff)
			}
		}
	}
	m := newMapper(testRoot, testDir, func(id string) ([]fileDiff, error) {
		r.diffs++
		if id != testRoot {
			t.Errorf("diff of %s", id)
		}
		return diff.Data, nil
	})
	for _, step := range rec.Steps {
		var out []provider.Event
		for _, raw := range step.Events {
			for _, ev := range m.Handle([]byte(rep.Replace(string(raw)))) {
				if ev.AgentSessionID != testRoot || ev.Time.IsZero() {
					t.Errorf("event %d without session or time: %+v", ev.Kind, ev)
				}
				out = append(out, ev)
			}
		}
		r.steps = append(r.steps, out)
	}
	return r
}

// all is every event of the replay, in order.
func (r *replayed) all() []provider.Event {
	var out []provider.Event
	for _, s := range r.steps {
		out = append(out, s...)
	}
	return out
}

// firstRecorded is the data of the first event of type typ in a recording
// that decodes into T and passes keep: the tests read the ids and texts
// the server chose from the recording instead of copying them.
func firstRecorded[T any](t *testing.T, rec *recordings.Recording, typ string, keep func(T) bool) T {
	t.Helper()
	for _, ev := range rec.Events() {
		var v T
		if ev.Type == typ && json.Unmarshal(ev.Data, &v) == nil && keep(v) {
			return v
		}
	}
	t.Fatalf("recording %s has no matching %s", rec.Meta.Name, typ)
	var zero T
	return zero
}

// textDelta is a session.text.delta.
type textDelta struct {
	SessionID          string `json:"sessionID"`
	AssistantMessageID string `json:"assistantMessageID"`
	Ordinal            int    `json:"ordinal"`
	Delta              string `json:"delta"`
}

// recordedDeltas is every text delta of our session in a recording, in
// order.
func recordedDeltas(t *testing.T, name string) []textDelta {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	var out []textDelta
	for _, ev := range rec.Events() {
		var d textDelta
		if ev.Type == evTextDelta && json.Unmarshal(ev.Data, &d) == nil && d.SessionID == recordings.Session {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		t.Fatalf("recording %s streams no text", name)
	}
	return out
}

// recordedReply is the text our session streamed in a recording.
func recordedReply(t *testing.T, name string) string {
	t.Helper()
	var b strings.Builder
	for _, d := range recordedDeltas(t, name) {
		b.WriteString(d.Delta)
	}
	return b.String()
}

// facts names the events as the session layer reads them; a streamed reply
// is one fact, its last text.
func facts(evs []provider.Event) []string {
	var out []string
	lastReply := ""
	for _, ev := range evs {
		sub := ""
		if ev.SubagentID != "" {
			sub = "sub "
		}
		var f string
		switch ev.Kind {
		case provider.EvPromptSubmitted:
			f = "prompt " + ev.Text
		case provider.EvProcessingStarted:
			f = "busy"
		case provider.EvProcessingFinished:
			f = "idle"
		case provider.EvResponse:
			if ev.ID == lastReply && len(out) > 0 {
				out[len(out)-1] = "reply " + ev.Text
				continue
			}
			lastReply = ev.ID
			f = "reply " + ev.Text
		case provider.EvToolStarted:
			f = sub + "tool " + ev.Tool
		case provider.EvToolFinished:
			f = sub + "tool " + ev.Tool + map[bool]string{true: " ok", false: " failed"}[ev.Success]
		case provider.EvPermissionRequested:
			f = "permission " + ev.Tool + ": " + ev.Permission.Text
			if ev.Question != nil {
				f = "question " + ev.Permission.Text
			}
		case provider.EvToolRejected:
			f = "rejected"
		case provider.EvPermissionResolved:
			f = "resolved " + map[provider.PermissionOutcome]string{provider.PermissionGranted: "yes", provider.PermissionDenied: "no", provider.PermissionClosed: "closed"}[ev.Resolution]
		case provider.EvTurnInterrupted:
			f = "interrupted"
		case provider.EvFilesModified:
			var files []string
			for _, fc := range ev.Files {
				files = append(files, fc.Path+" "+fc.Status)
			}
			f = sub + "files " + strings.Join(files, ", ")
		case provider.EvUsage:
			f = fmt.Sprintf("usage %s %d/%d", ev.Usage.Model, ev.Usage.Input, ev.Usage.Output)
		case provider.EvCompactingStarted:
			f = "compacting"
		case provider.EvCompactingFinished:
			f = "compacted"
		case provider.EvSubagentStarted:
			f = "subagent " + ev.Source
		case provider.EvSubagentStopped:
			f = "subagent stopped"
		case provider.EvFailed:
			f = "error " + ev.Error.Text
			if ev.External != "" {
				f += " (" + string(ev.External) + ")"
			}
		case provider.EvRetrying:
			f = "retrying " + string(ev.External)
		default:
			f = fmt.Sprintf("kind %d", ev.Kind)
		}
		if ev.Kind != provider.EvResponse {
			lastReply = ""
		}
		out = append(out, f)
	}
	return out
}

// fsmInput is the FSM input the session layer makes of a provider event
// (session.liveSession.handle); ok is false for those that only publish.
func fsmInput(ev provider.Event) (fsm.Input, bool) {
	switch ev.Kind {
	case provider.EvProcessingStarted:
		return fsm.ProcessingStarted(), true
	case provider.EvProcessingFinished:
		return fsm.ProcessingFinished(), true
	case provider.EvToolStarted:
		return fsm.ToolStarted(ev.Tool), ev.SubagentID == ""
	case provider.EvToolFinished:
		return fsm.ToolFinished(ev.Tool, ev.ToolUseID), ev.SubagentID == ""
	case provider.EvPermissionRequested:
		return fsm.PermissionRequested(ev.Tool, ev.ToolUseID, ev.Permission), true
	case provider.EvPermissionResolved:
		outcome := map[provider.PermissionOutcome]koewire.ChatPermissionOutcome{
			provider.PermissionGranted: koewire.ChatPermissionOutcomeAllowed,
			provider.PermissionDenied:  koewire.ChatPermissionOutcomeDenied,
			provider.PermissionClosed:  koewire.ChatPermissionOutcomeClosed,
		}[ev.Resolution]
		return fsm.PermissionResolved(ev.ToolUseID, outcome), true
	case provider.EvToolRejected, provider.EvTurnInterrupted:
		return fsm.TurnInterrupted(), true
	case provider.EvCompactingStarted:
		return fsm.CompactingStarted(), true
	case provider.EvCompactingFinished:
		return fsm.CompactingFinished(), true
	case provider.EvSubagentStarted:
		return fsm.SubagentStarted(ev.SubagentID), true
	case provider.EvSubagentStopped:
		return fsm.SubagentStopped(ev.SubagentID), true
	case provider.EvResponse:
		return fsm.ResponseReceived(ev.Text), true
	case provider.EvFailed:
		return fsm.SessionFailed(ev.Error.Text), true
	}
	return fsm.Input{}, false
}

// engineInput is what the engine itself feeds the FSM when it makes a
// recorded request (session.Manager: SendPrompt, AnswerPermission,
// AnswerQuestion, Cancel). An answer is for the request the session shows,
// the head of ctx's queue, as a client's answer naming none.
func engineInput(req recordings.Line, ctx fsm.Context) (fsm.Input, bool) {
	head, _ := ctx.Head()
	_, rest, ok := strings.Cut(req.Path, "/api/session/"+recordings.Session+"/")
	if !ok {
		return fsm.Input{}, false
	}
	switch {
	case rest == "prompt" || rest == "compact":
		return fsm.UserPromptSubmitted("", "", ""), true
	case rest == "interrupt":
		return fsm.UserCancelled(), true
	case strings.HasPrefix(rest, "permission/"):
		var b struct {
			Decision string `json:"decision"`
		}
		_ = json.Unmarshal(req.Body, &b)
		return fsm.PermissionResponded(head.ToolUseID, b.Decision != replyReject, b.Decision == replyAlways), true
	case strings.HasPrefix(rest, "form/"):
		return fsm.PermissionResponded(head.ToolUseID, req.Method == http.MethodPost, false), true
	}
	return fsm.Input{}, false
}

// fsmTrace runs a replay through the session FSM, with the engine's own
// inputs at each request, from ready; it returns the states it went
// through (repeats dropped) and the context at the end.
func fsmTrace(t *testing.T, r *replayed) ([]fsm.State, fsm.Context) {
	t.Helper()
	state, ctx := fsm.StateReady, fsm.Context{AgentSessionID: testRoot}
	trace := []fsm.State{state}
	send := func(in fsm.Input) {
		if res, ok := fsm.Transition(state, in, ctx); ok {
			state, ctx = res.State, res.Context
			if trace[len(trace)-1] != state {
				trace = append(trace, state)
			}
		}
	}
	for i, step := range r.rec.Steps {
		if in, ok := engineInput(step.Request, ctx); ok {
			send(in)
		}
		for _, ev := range r.steps[i] {
			if in, ok := fsmInput(ev); ok {
				send(in)
			}
		}
	}
	return trace, ctx
}

// TestMapperRecordings: every recording of OpenCode 2, turned into the
// session's events, and those through the session FSM.
func TestMapperRecordings(t *testing.T) {
	const reply = "Hello from the scripted model. This answer streams in pieces."
	usage := "usage scripted/model 1200/30"
	ready, processing, permission, compacting := fsm.StateReady, fsm.StateProcessing, fsm.StateAwaitingPermission, fsm.StateCompacting
	cases := []struct {
		name  string
		facts []string
		trace []fsm.State
		diffs int
	}{
		{"text", []string{"busy", "prompt [text] Say hello.", "reply " + reply, usage, "idle"},
			[]fsm.State{ready, processing, ready}, 0},
		{"tool_completed", []string{"busy", "prompt [read] Read notes.txt.", "tool read", "tool read ok", usage, "reply Done.", usage, "idle"},
			[]fsm.State{ready, processing, ready}, 0},
		{"tool_error", []string{"busy", "prompt [read-missing] Read missing.txt.", "tool read", "tool read failed", usage, "reply Done.", usage, "idle"},
			[]fsm.State{ready, processing, ready}, 0},
		// The engine's answer closes the request; OpenCode's reply then
		// reports it resolved, which finds it closed.
		{"permission", []string{"busy", "prompt [bash] Run echo hi.", "tool shell", "permission shell: echo hi", "resolved yes", "tool shell ok", usage, "reply Done.", usage, "idle"},
			[]fsm.State{ready, processing, permission, processing, ready}, 0},
		// A refusal closes the request; the step fails (its usage still
		// counted) and the interrupted execution is the turn's end.
		{"permission_reject", []string{"busy", "prompt [bash] Run echo hi.", "tool shell", "permission shell: echo hi", "resolved no", "rejected", "tool shell failed", usage, "interrupted"},
			[]fsm.State{ready, processing, permission, processing, ready}, 0},
		// Both permissions are reported when asked, and the session waits
		// until both are answered.
		{"permission_parallel", []string{"busy", "prompt [bash2] Run two commands.", "tool shell", "tool shell", "permission shell: echo one",
			"permission shell: echo two", "resolved yes", "resolved yes", "tool shell ok", "tool shell ok", usage, "reply Done.", usage, "idle"},
			[]fsm.State{ready, processing, permission, processing, ready}, 0},
		// The reject of one closes the other too (OpenCode drops every
		// permission of the session).
		{"permission_parallel_reject", []string{"busy", "prompt [bash2] Run two commands.", "tool shell", "tool shell", "permission shell: echo one",
			"permission shell: echo two", "resolved no", "resolved no", "rejected", "tool shell failed", "tool shell failed", usage, "interrupted"},
			[]fsm.State{ready, processing, permission, processing, ready}, 0},
		{"file_edited", []string{"busy", "prompt [write] Write hello.txt.", "tool write", "permission write: hello.txt", "resolved yes", "tool write ok", "files hello.txt added", usage, "reply Done.", usage, "idle"},
			[]fsm.State{ready, processing, permission, processing, ready}, 1},
		{"question", []string{"busy", "prompt [question] Ask me for a color.", "tool question", "question Which color do you prefer?", "resolved yes", "tool question ok", usage, "reply Done.", usage, "idle"},
			[]fsm.State{ready, processing, permission, processing, ready}, 0},
		{"question_reject", []string{"busy", "prompt [question] Ask me for a color.", "tool question", "question Which color do you prefer?", "resolved no", "rejected", "tool question failed", usage, "interrupted"},
			[]fsm.State{ready, processing, permission, processing, ready}, 0},
		{"subagent", nil, []fsm.State{ready, processing, ready}, 0},
		{"compacted", nil, []fsm.State{ready, processing, ready, processing, compacting, processing, ready}, 0},
		{"session_error", nil, []fsm.State{ready, processing, ready}, 0},
		// How much of the slow answer streams before the interrupt depends
		// on the run: the recording says.
		{"abort", []string{"busy", "prompt [slow] Write a long answer.", "reply " + recordedReply(t, "abort"), "interrupted"},
			[]fsm.State{ready, processing, fsm.StateCancelling, ready}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := replayRecording(t, c.name)
			got := facts(r.all())
			if c.facts == nil {
				c.facts = wantFacts[c.name]
			}
			if strings.Join(got, "\n") != strings.Join(c.facts, "\n") {
				t.Errorf("facts:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(c.facts, "\n  "))
			}
			trace, ctx := fsmTrace(t, r)
			if fmt.Sprint(trace) != fmt.Sprint(c.trace) {
				t.Errorf("FSM went %v, want %v", trace, c.trace)
			}
			if len(ctx.Pending) != 0 || len(ctx.ActiveSubagentIDs) != 0 || ctx.CurrentTool != "" {
				t.Errorf("FSM ends with %+v", ctx)
			}
			if r.diffs != c.diffs {
				t.Errorf("%d diff reads, want %d", r.diffs, c.diffs)
			}
		})
	}
}

// wantFacts are the longer expectations of TestMapperRecordings.
var wantFacts = map[string][]string{
	// The subagent tool ends at once; the child runs on its own and, once
	// it is over, its answer reaches the parent as a later message, which
	// the turn goes on with.
	"subagent": {"busy", "prompt [task] Ask a subagent to say hi.", "tool subagent", "subagent general", "tool subagent ok",
		"usage scripted/model 1200/30", "reply Done.", "subagent stopped", "usage scripted/model 1200/30",
		"reply Scripted summary.", "usage scripted/model 1200/30", "idle"},
	"compacted": {"busy", "prompt [text] Say hello.", "reply Hello from the scripted model. This answer streams in pieces.",
		"usage scripted/model 1200/30", "idle", "busy", "compacting", "compacted", "idle"},
	"session_error": {"busy", "prompt [fail] Fail.", "error The scripted model refuses this prompt.", "idle"},
}

// TestMapperIDs: a reply is handed once, whole, under its message and
// ordinal (its streamed pieces joined), a tool call goes by its message and
// call, its permission by the request's id with the call as ToolCallID,
// and a subagent is the child session.
func TestMapperIDs(t *testing.T) {
	r := replayRecording(t, "text")
	var replies []provider.Event
	for _, ev := range r.all() {
		if ev.Kind == provider.EvResponse {
			replies = append(replies, ev)
		}
	}
	deltas := recordedDeltas(t, "text")
	if len(replies) != 1 {
		t.Fatalf("%d replies of %d streamed pieces, want one", len(replies), len(deltas))
	}
	whole := ""
	for _, d := range deltas {
		whole += d.Delta
	}
	if want := replyKey(deltas[0].AssistantMessageID, deltas[0].Ordinal); replies[0].ID != want {
		t.Errorf("reply id %q, want %q", replies[0].ID, want)
	}
	if replies[0].Text != whole {
		t.Errorf("reply %q, want the whole %q", replies[0].Text, whole)
	}

	r = replayRecording(t, "permission")
	var tool, perm provider.Event
	for _, ev := range r.all() {
		switch ev.Kind {
		case provider.EvToolStarted:
			tool = ev
		case provider.EvPermissionRequested:
			perm = ev
		}
	}
	if !strings.HasPrefix(tool.ToolUseID, "msg_") || !strings.Contains(tool.ToolUseID, "/call_") || perm.ToolCallID != tool.ToolUseID ||
		!strings.HasPrefix(perm.ToolUseID, "per_") || !perm.AllowAlways || len(perm.Raw) == 0 || !strings.Contains(string(perm.Input), `"echo hi"`) {
		t.Errorf("tool %+v, permission %+v", tool, perm)
	}
	if !strings.Contains(string(tool.Input), `"echo hi"`) {
		t.Errorf("tool input %s", tool.Input)
	}

	r = replayRecording(t, "question")
	for _, ev := range r.all() {
		if ev.Kind != provider.EvPermissionRequested {
			continue
		}
		q := ev.Question
		if ev.Tool != provider.QuestionTool || q == nil || len(q.Questions) != 1 || len(q.Questions[0].Options) != 2 ||
			q.Questions[0].Options[0].Label != "Red" || *q.Questions[0].Header != "Color" || q.CurrentIndex != 0 || q.Answers == nil ||
			!strings.HasPrefix(ev.ToolUseID, "frm_") && !strings.HasPrefix(ev.ToolUseID, "form_") || !strings.Contains(ev.ToolCallID, "/call_") {
			t.Errorf("question %+v", ev)
		}
	}

	r = replayRecording(t, "subagent")
	var sub string
	for _, ev := range r.all() {
		switch ev.Kind {
		case provider.EvSubagentStarted:
			sub = ev.SubagentID
		case provider.EvToolStarted, provider.EvToolFinished:
			if ev.Tool == subagentTool && ev.SubagentID != "" {
				t.Errorf("the subagent tool is ours: %+v", ev)
			}
		case provider.EvResponse:
			if strings.Contains(ev.Text, "Hi from the subagent") {
				t.Errorf("a subagent's text as our reply: %q", ev.Text)
			}
		}
	}
	child := firstRecorded(t, r.rec, evSessionCreated, func(c struct {
		SessionID string `json:"sessionID"`
		ParentID  string `json:"parentID"`
	}) bool {
		return c.ParentID == recordings.Session
	}).SessionID
	if sub == "" || sub != child {
		t.Errorf("subagent %q, want the recorded child %q", sub, child)
	}
}

// ev is an OpenCode 2 event of type typ with data.
func event(t *testing.T, typ string, data any) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": typ, "data": data})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestMapperForgetsTheOldest: a long session's tools and texts are
// remembered only for the last recentMax of each; every new one is still
// reported once.
func TestMapperForgetsTheOldest(t *testing.T) {
	m := newMapper(testRoot, testDir, nil)
	m.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": testRoot}))
	n := recentMax + 10
	var usages, replies, tools int
	for i := range n {
		msg := fmt.Sprintf("msg_%05d", i)
		events := [][]byte{
			event(t, evStepStarted, map[string]any{"sessionID": testRoot, "assistantMessageID": msg, "model": map[string]any{"id": "m", "providerID": "p"}}),
			event(t, evTextEnded, map[string]any{"sessionID": testRoot, "assistantMessageID": msg, "ordinal": 0, "text": "hi"}),
			event(t, evToolInputStarted, map[string]any{"sessionID": testRoot, "assistantMessageID": msg, "id": "call_1", "name": "shell"}),
			event(t, evToolCalled, map[string]any{"sessionID": testRoot, "assistantMessageID": msg, "id": "call_1", "input": map[string]any{"command": "ls"}}),
			event(t, evStepEnded, map[string]any{"sessionID": testRoot, "assistantMessageID": msg, "tokens": map[string]any{"input": 1}}),
		}
		for _, raw := range events {
			for _, ev := range m.Handle(raw) {
				switch ev.Kind {
				case provider.EvUsage:
					usages++
				case provider.EvResponse:
					replies++
				case provider.EvToolStarted:
					tools++
				}
			}
		}
	}
	if usages != n || replies != n || tools != n {
		t.Fatalf("usage %d, replies %d, tools %d of %d", usages, replies, tools, n)
	}
	for name, l := range map[string]int{"names": m.names.Len(), "inputs": m.inputs.Len(), "models": m.models.Len()} {
		if l != recentMax {
			t.Errorf("%s keeps %d, want %d", name, l, recentMax)
		}
	}
}

// TestMapperIgnoresOtherSessions: events of a session that is neither ours
// nor a child of ours are dropped.
func TestMapperIgnoresOtherSessions(t *testing.T) {
	m := newMapper("ses_other", testDir, nil)
	rep := recordings.Replacer(testRoot, testDir, "/tmp/root", "/home/u")
	rec, err := recordings.Load("subagent")
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range rec.Events() {
		b, _ := json.Marshal(ev)
		if out := m.Handle([]byte(rep.Replace(string(b)))); len(out) > 0 {
			t.Fatalf("%s gave %+v", ev.Type, out)
		}
	}
}

// TestMapperFilesFromDiff: a step's files come with the counts and the
// kind GET /api/session/:id/diff gives, relative to the session's folder.
// The HTTP call is made without the mapper's lock.
func TestMapperFilesFromDiff(t *testing.T) {
	var m *mapper
	m = newMapper(testRoot, testDir, func(string) ([]fileDiff, error) {
		if !m.mu.TryLock() {
			t.Error("diff read with the mapper's lock held")
		} else {
			m.mu.Unlock()
		}
		return []fileDiff{{File: "a.txt", Additions: 3, Deletions: 1, Status: "modified"}, {File: "b/c.go", Additions: 7, Status: "added"}}, nil
	})
	m.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": testRoot}))
	out := m.Handle(event(t, evStepEnded, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_1",
		"files": []string{"a.txt", testDir + "/b/c.go", "d.txt"}}))
	if len(out) != 1 || out[0].Kind != provider.EvFilesModified {
		t.Fatalf("step end gave %+v", out)
	}
	got, _ := json.Marshal(out[0].Files)
	want := `[{"path":"a.txt","status":"modified","additions":3,"deletions":1},{"path":"b/c.go","status":"added","additions":7,"deletions":0},` +
		`{"path":"d.txt","status":"modified","additions":0,"deletions":0}]`
	if string(got) != want {
		t.Errorf("files %s, want %s", got, want)
	}
}

func TestReadSSE(t *testing.T) {
	in := ": comment\n" +
		"event: message\n" +
		"data: {\"a\":1}\n\n" +
		"data:{\"b\":\n" +
		"data: 2}\n" +
		"id: 7\n\n" +
		"\n" +
		"data: last\n\n"
	var got []string
	err := readSSE(strings.NewReader(in), func(d []byte) bool {
		got = append(got, string(d))
		return true
	})
	if want := []string{`{"a":1}`, "{\"b\":\n2}", "last"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("events %q, want %q", got, want)
	}
	if err == nil {
		t.Error("the end of the stream is not reported")
	}
}

// TestEventsUnauthorized: the stream needs the server's password.
func TestEventsUnauthorized(t *testing.T) {
	r := newRig(t)
	s, err := r.open("S-sse-auth", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	c := *s.srv.client
	c.Password = "wrong"
	if _, err := c.Subscribe(t.Context()); !isStatus(err, http.StatusUnauthorized) {
		t.Fatalf("subscribe with a wrong password: %v", err)
	}
}

// TestEventsFromServer: a session opened on the fake server replaying a
// recording gets, over its authenticated event stream, the same events as
// the mapper fed the recording directly, step by step, and reads the diff
// of what it edited.
func TestEventsFromServer(t *testing.T) {
	for _, name := range []string{"text", "permission", "file_edited", "question", "subagent", "compacted"} {
		t.Run(name, func(t *testing.T) {
			want := replayRecording(t, name)
			r := newRig(t, script.EnvRecording+"="+name)
			s, err := r.open("S-sse-"+name, provider.SessionConfig{})
			if err != nil {
				t.Fatal(err)
			}
			if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvStarted {
				t.Fatalf("first event %+v", ev)
			}
			id := s.AgentSessionID()
			ctx := testutil.Context(t, 20*time.Second)
			var got []provider.Event
			for i, step := range want.rec.Steps {
				req := step.Request
				if i > 0 {
					path := strings.ReplaceAll(req.Path, recordings.Session, id)
					var body any
					if len(req.Body) > 0 {
						body = req.Body
					}
					if err := s.srv.client.do(ctx, req.Method, path, nil, body, nil); err != nil {
						t.Fatalf("step %d %s %s: %v", i, req.Method, path, err)
					}
				}
				for range want.steps[i] {
					got = append(got, providertest.NextEvent(t, s))
				}
			}
			select {
			case ev := <-s.Events():
				t.Errorf("an event more: %+v", ev)
			case <-time.After(100 * time.Millisecond):
			}
			if g, w := strings.Join(facts(got), "\n"), strings.Join(facts(want.all()), "\n"); g != w {
				t.Errorf("events from the server:\n%s\nwant:\n%s", g, w)
			}
			diffs := 0
			for _, req := range script.ReadLog(t, r.log) {
				if req.Method == http.MethodGet && req.Path == "/api/session/"+id+"/diff" && req.Status == http.StatusOK {
					diffs++
				}
				if req.Path == "/api/event" && req.Status != http.StatusOK {
					t.Errorf("event stream answered %d", req.Status)
				}
			}
			if diffs != want.diffs {
				t.Errorf("%d diff reads, want %d", diffs, want.diffs)
			}
		})
	}
}

// TestMapperRepliesAroundATool: text → tool → text in two steps gives two
// replies, each once and whole, in order: the first when the agent goes on
// to the tool, the second when its text ends. A late end of a reply handed
// changes nothing, and the turn's end hands nothing more.
func TestMapperRepliesAroundATool(t *testing.T) {
	m := newMapper(testRoot, "", nil)
	var out []provider.Event
	h := func(typ string, data map[string]any) {
		data["sessionID"] = testRoot
		out = append(out, m.Handle(event(t, typ, data))...)
	}
	h(evExecutionStarted, map[string]any{})
	for _, d := range []string{"Let me ", "look. ", "One ", "moment."} {
		h(evTextDelta, map[string]any{"assistantMessageID": "msg_a", "ordinal": 0, "delta": d})
	}
	h(evToolInputStarted, map[string]any{"assistantMessageID": "msg_a", "id": "call_1", "name": "shell"})
	h(evToolCalled, map[string]any{"assistantMessageID": "msg_a", "id": "call_1", "input": map[string]any{"command": "ls"}})
	h(evToolSuccess, map[string]any{"assistantMessageID": "msg_a", "id": "call_1", "content": []map[string]any{{"type": "text", "text": "a.txt"}}})
	for _, d := range []string{"There ", "is one ", "file."} {
		h(evTextDelta, map[string]any{"assistantMessageID": "msg_b", "ordinal": 0, "delta": d})
	}
	h(evTextEnded, map[string]any{"assistantMessageID": "msg_b", "ordinal": 0, "text": "There is one file."})
	h(evTextEnded, map[string]any{"assistantMessageID": "msg_a", "ordinal": 0, "text": "Let me look. One moment!"})
	h(evExecutionSucceeded, map[string]any{})
	var got []string
	for _, ev := range out {
		switch ev.Kind {
		case provider.EvResponse:
			got = append(got, ev.ID+"="+ev.Text)
		case provider.EvToolStarted, provider.EvToolFinished:
			got = append(got, "tool "+ev.ToolUseID)
		}
	}
	want := []string{"msg_a#0=Let me look. One moment.", "tool msg_a/call_1", "tool msg_a/call_1", "msg_b#0=There is one file."}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestMapperResetClosesReplies: /clear (Reset) and the server's end
// (serverEnded) hand the reply still open, with what came, as the old
// session's, then report its open request resolved, not granted: nobody
// can answer it any more. Then the turn ends (processing_finished): the
// server's end reports its error before it.
func TestMapperResetClosesReplies(t *testing.T) {
	for _, end := range []string{"reset", "server"} {
		t.Run(end, func(t *testing.T) {
			m := newMapper(testRoot, "", nil)
			m.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": testRoot}))
			m.Handle(event(t, evTextDelta, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_a", "ordinal": 0, "delta": "Half"}))
			ask(t, m, "per_1")
			var evs []provider.Event
			if end == "reset" {
				evs = m.Reset("ses_new")
				if len(evs) != 3 || evs[2].Kind != provider.EvProcessingFinished || evs[2].AgentSessionID != testRoot {
					t.Fatalf("events %+v", evs)
				}
			} else {
				evs = m.serverEnded(provider.Event{Kind: provider.EvFailed})
				if len(evs) != 4 || evs[2].Kind != provider.EvFailed || evs[3].Kind != provider.EvProcessingFinished || evs[3].AgentSessionID != testRoot {
					t.Fatalf("events %+v", evs)
				}
			}
			evs = evs[:2]
			if evs[0].Kind != provider.EvResponse || evs[0].Text != "Half" || evs[0].AgentSessionID != testRoot ||
				evs[1].Kind != provider.EvPermissionResolved || evs[1].ToolUseID != "per_1" || evs[1].Resolution != provider.PermissionClosed || evs[1].AgentSessionID != testRoot {
				t.Fatalf("events %+v", evs)
			}
			if _, open := m.Open("per_1"); open {
				t.Error("the request is still open")
			}
		})
	}
}

// TestMapperTurnEndLeavesChildRunning: an execution that ends with a
// tool still running and a subagent's session still running ends, in this
// order: the reply left open handed with what came, each tool left open
// finished as failed in the order it started, the child left running, and
// one processing_finished. A late success of a tool the end closed
// reports nothing.
func TestMapperTurnEndLeavesChildRunning(t *testing.T) {
	for _, end := range []string{evExecutionSucceeded, evExecutionInterrupted} {
		t.Run(end, func(t *testing.T) {
			m := newMapper(testRoot, workDir, nil)
			evs := turnEndEvents(t, testRoot, "msg_user", "msg_reply")
			last := len(evs) - 3 // the execution's end, a late tool success, a usage
			for _, e := range evs[:last] {
				m.Handle([]byte(e))
			}
			endEvent := event(t, end, map[string]any{"sessionID": testRoot, "reason": "user"})
			var got []string
			for _, ev := range m.Handle(endEvent) {
				f := facts([]provider.Event{ev})[0]
				switch ev.Kind {
				case provider.EvToolFinished:
					f += " " + ev.ToolUseID
				case provider.EvSubagentStopped:
					f += " " + ev.SubagentID
				}
				got = append(got, f)
			}
			final := "idle"
			if end == evExecutionInterrupted {
				final = "interrupted"
			}
			want := []string{"reply " + providertest.TurnEndReply, "tool shell failed msg_reply/call_9", "tool shell failed msg_reply/call_1", final}
			child := m.Handle(event(t, evExecutionSucceeded, map[string]any{"sessionID": "ses_child"}))
			if len(child) != 1 || child[0].Kind != provider.EvSubagentStopped || child[0].SubagentID != "ses_child" {
				t.Fatalf("child end %+v", child)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("the end %q, want %q", got, want)
			}
			if out := m.Handle([]byte(evs[len(evs)-2])); len(out) != 0 {
				t.Errorf("after the end, a tool's success gave %+v", out)
			}
			if m.Running() {
				t.Error("the turn still runs")
			}
		})
	}
}

// TestMapperRetry: a retry OpenCode schedules on its own whose error is a
// usage limit, the service's or no answer (by its type, or its HTTP
// status) is
// EvRetrying, with its time; one of another cause emits nothing, and the
// turn works on. A retry with no turn running, or of a subagent's session,
// is not the session's.
func TestMapperRetry(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC).UnixMilli()
	retry := func(session string, e map[string]any) []byte {
		return event(t, evRetryScheduled, map[string]any{"sessionID": session, "attempt": 2, "at": at, "error": e})
	}
	for _, tc := range []struct {
		name string
		err  map[string]any
		want provider.ExternalCause
	}{
		{"rate limit", map[string]any{"type": "provider.rate-limit", "message": "Too many requests", "status": 429}, provider.ExternalUsageLimit},
		{"go limit", map[string]any{"type": "provider.go-limit", "message": "Go limit reached"}, provider.ExternalUsageLimit},
		{"overloaded", map[string]any{"type": "provider.internal", "message": "Overloaded", "status": 529}, provider.ExternalService},
		{"by status", map[string]any{"type": "provider.unknown", "message": "busy", "status": 503}, provider.ExternalService},
		// Recorded with 2.5.1, the model's address refused.
		{"no network", map[string]any{"type": "provider.transport", "message": "ECONNREFUSED: Unable to connect. Is the computer able to access the url?"}, provider.ExternalNetwork},
		{"other", map[string]any{"type": "provider.invalid-output", "message": "bad"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMapper(testRoot, workDir, nil)
			if out := m.Handle(retry(testRoot, tc.err)); len(out) != 0 {
				t.Fatalf("a retry with no turn gave %+v", out)
			}
			if out := m.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": testRoot})); len(out) != 1 || out[0].Kind != provider.EvProcessingStarted {
				t.Fatalf("start gave %+v", out)
			}
			out := m.Handle(retry(testRoot, tc.err))
			if tc.want == "" {
				if len(out) != 0 {
					t.Fatalf("a retry of no such cause gave %+v", out)
				}
			} else if len(out) != 1 || out[0].Kind != provider.EvRetrying || out[0].External != tc.want || out[0].RetryAt.UnixMilli() != at {
				t.Fatalf("the retry gave %+v", out)
			}
			if out := m.Handle(retry("ses_child", tc.err)); len(out) != 0 {
				t.Fatalf("a subagent's retry gave %+v", out)
			}
			if !m.Running() {
				t.Fatal("the retry ended the turn")
			}
		})
	}
}

// A user's message queued in a session that is neither ours nor a
// subagent's is the stranger the session may follow (session.follow),
// taken once, with whether the server created it since the stream opened;
// a subagent's message, a synthetic one and our own are not.
func TestMapperStranger(t *testing.T) {
	m := newMapper(testRoot, testDir, nil)
	ev := func(typ string, data map[string]any) []byte {
		b, _ := json.Marshal(map[string]any{"type": typ, "data": data})
		return b
	}
	queued := func(session, kind string) []byte {
		return ev(evInboxEnqueued, map[string]any{"sessionID": session, "inboxID": "msg_" + session,
			"item": map[string]any{"type": kind, "payload": map[string]any{"text": "hola"}}})
	}
	m.Handle(ev(evSessionCreated, map[string]any{"sessionID": "ses_child", "parentID": testRoot}))
	m.Handle(ev(evSessionCreated, map[string]any{"sessionID": "ses_new"}))
	for _, raw := range [][]byte{queued(testRoot, messageUser), queued("ses_child", messageUser), queued("ses_new", "synthetic")} {
		m.Handle(raw)
		if id, _ := m.TakeStranger(); id != "" {
			t.Fatalf("%s: stranger %q", raw, id)
		}
	}
	m.Handle(queued("ses_new", messageUser))
	if id, created := m.TakeStranger(); id != "ses_new" || !created {
		t.Fatalf("stranger %q created %v, want ses_new created", id, created)
	}
	if id, _ := m.TakeStranger(); id != "" {
		t.Fatalf("taken twice: %q", id)
	}
	m.Handle(queued("ses_old", messageUser))
	if id, created := m.TakeStranger(); id != "ses_old" || created {
		t.Fatalf("stranger %q created %v, want ses_old not created now", id, created)
	}
}

func TestChildLifetime(t *testing.T) {
	for _, status := range []string{evExecutionSucceeded, evExecutionFailed, evExecutionInterrupted} {
		t.Run(status, func(t *testing.T) {
			m := newMapper(testRoot, workDir, nil)
			send := func(kind, id string) []provider.Event {
				return m.Handle(event(t, kind, map[string]any{"sessionID": id, "parentID": testRoot, "assistantMessageID": "reply", "id": "call", "name": "shell", "input": map[string]any{"command": "ls"}}))
			}
			start := send(evExecutionStarted, testRoot)
			child := send(evSessionCreated, "kid")
			send(evExecutionStarted, "kid")
			m.Handle(event(t, evJobUpdated, map[string]any{"info": map[string]any{
				"id": "kid", "sessionID": testRoot, "childSessionID": "kid", "kind": "subagent", "status": "running", "agent": "General", "description": "Review",
			}}))
			parentEnd := send(evExecutionSucceeded, testRoot)
			if len(parentEnd) != 1 || len(parentEnd[0].Background) != 1 || parentEnd[0].Background[0].Description != "Review" {
				t.Fatalf("background %+v", parentEnd)
			}
			if m.Running() || !m.turn.Subagents.Running("kid") {
				t.Fatal("expected only child running")
			}
			send(evToolInputStarted, "kid")
			send(evToolCalled, "kid")
			if req := send(evPermissionAsked, "kid"); len(req) != 1 || req[0].SubagentID != "kid" {
				t.Fatalf("child request %+v", req)
			}
			if m.Running() {
				t.Error("child reopened parent")
			}
			out := send(status, "kid")
			providertest.CheckChildLifetime(t, start, child, parentEnd, out)
			if len(out) == 0 || out[len(out)-1].Kind != provider.EvSubagentStopped || m.Running() || m.turn.Subagents.Running("kid") {
				t.Fatalf("end %+v, running %v", out, m.Running())
			}
		})
	}
}
