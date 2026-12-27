// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/fakecodex/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// recDir is the folder the recordings' {{dir}} stands for in these tests.
var recDir = providertest.AbsPath("work", "proj")

// atRecDir is raw, JSON of a recording, with its {{dir}} replaced by
// recDir, escaped as JSON.
func atRecDir(raw string) string { return recfile.Placeholders(recordings.Dir, recDir).Replace(raw) }

// replayInto feeds the notifications a recording's server sent to a
// mapper following its main thread, and returns the events, in order.
// before, when set, is called before each client step with its method.
func replayInto(t *testing.T, m *mapper, name string, before func(method string, params json.RawMessage)) []provider.Event {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	var out []provider.Event
	for _, st := range rec.Steps {
		c := recordings.Decode(st.Client)
		if before != nil && c.Method != "" {
			before(c.Method, c.Params)
		}
		for _, raw := range st.Server {
			msg := recordings.Decode([]byte(atRecDir(string(raw))))
			if !msg.IsNotification() {
				continue
			}
			for _, ev := range m.handle(msg.Method, msg.Params) {
				out = append(out, ev.Event)
			}
		}
	}
	return out
}

func newRecMapper() *mapper {
	m := newMapper(recDir, &agentkit.PromptIDs{})
	m.reset(recordings.Thread, scriptedmodel.Name)
	return m
}

// recordedClientID is the clientUserMessageId of a recorded turn/start,
// which the user message of its turn echoes as clientId.
func recordedClientID(params json.RawMessage) string {
	var p struct {
		ID string `json:"clientUserMessageId"`
	}
	_ = json.Unmarshal(params, &p)
	return p.ID
}

func ofKind(evs []provider.Event, k provider.EventKind) []provider.Event {
	var out []provider.Event
	for _, ev := range evs {
		if ev.Kind == k {
			out = append(out, ev)
		}
	}
	return out
}

// Recording command_edit: every tool gives tool_started and
// tool_finished with its input, output and success; the edit also gives
// files_modified with the path and the kind of change; the token use is
// reported once per model call, with the cached and cache-written tokens
// apart from the rest of the input.
func TestEventsCommandAndEdit(t *testing.T) {
	m := newRecMapper()
	evs := replayInto(t, m, "command_edit", nil)

	started, finished := ofKind(evs, provider.EvToolStarted), ofKind(evs, provider.EvToolFinished)
	var names []string
	for _, ev := range started {
		names = append(names, ev.Tool)
	}
	if want := []string{"mcp__koecode-test__echo", ToolCommand, ToolFileChange}; !slices.Equal(names, want) {
		t.Fatalf("tools %v, want %v", names, want)
	}
	if len(finished) != 3 {
		t.Fatalf("%d tools finished", len(finished))
	}
	for i, ev := range finished {
		if ev.ToolUseID != started[i].ToolUseID || !ev.Success || len(ev.Input) == 0 || len(ev.Output) == 0 {
			t.Fatalf("tool %d: %+v", i, ev)
		}
	}
	if s := string(started[0].Input); s != `{"text":"hi"}` {
		t.Fatalf("mcp input %s", s)
	}
	if s := string(started[1].Input); !strings.Contains(s, "touch koe-marker.txt") {
		t.Fatalf("command input %s", s)
	}
	if s := string(started[2].Input); s != `{"changes":[{"path":"notes.txt","kind":"add"}]}` {
		t.Fatalf("file change input %s", s)
	}
	if s := string(finished[2].Output); s != `"hello\n"` {
		t.Fatalf("file change output %s", s)
	}
	files := ofKind(evs, provider.EvFilesModified)
	if len(files) != 1 || len(files[0].Files) != 1 {
		t.Fatalf("files_modified %+v", files)
	}
	if f := files[0].Files[0]; f.Path != "notes.txt" || f.Status != "added" || f.Additions != 1 || f.Deletions != 0 {
		t.Fatalf("file %+v", f)
	}

	usage := ofKind(evs, provider.EvUsage)
	// Four model calls in this recording (a tool each, then the answer),
	// one thread/tokenUsage/updated each, with the scripted model's
	// usage.
	if len(usage) != 4 {
		t.Fatalf("%d usage events, want one per model call (4)", len(usage))
	}
	for _, ev := range usage {
		if u := ev.Usage; u.Input != 1200 || u.Output != 30 || u.CacheRead != 0 || u.CacheCreate5m != 0 || u.Model != scriptedmodel.Name {
			t.Fatalf("usage %+v", u)
		}
	}

	resp := ofKind(evs, provider.EvResponse)
	if len(resp) == 0 || resp[len(resp)-1].Text != "Done." || resp[len(resp)-1].ID == "" {
		t.Fatalf("answers %+v", resp)
	}
	k := kinds(evs)
	if k[len(k)-1] != provider.EvProcessingFinished || len(ofKind(evs, provider.EvProcessingStarted)) != 1 {
		t.Fatalf("events %v", k)
	}
}

// Recording text: the answer streams in deltas and is handed once, whole,
// with its item's id, before processing_finished; reasoning never reaches
// the events.
func TestEventsText(t *testing.T) {
	m := newRecMapper()
	evs := replayInto(t, m, "text", func(method string, params json.RawMessage) {
		if method == "turn/start" {
			m.expect(recordedClientID(params), "m-1", "ping")
		}
	})
	if evs[0].Kind != provider.EvProcessingStarted || evs[1].Kind != provider.EvPromptSubmitted || evs[1].MessageID != "m-1" {
		t.Fatalf("events %v", kinds(evs))
	}
	if n := len(ofKind(evs, provider.EvPromptSubmitted)); n != 1 {
		t.Fatalf("%d prompts", n)
	}
	resp := ofKind(evs, provider.EvResponse)
	var texts []string
	for _, ev := range resp {
		texts = append(texts, ev.Text)
		if ev.ID != resp[0].ID {
			t.Fatalf("answer ids %+v", resp)
		}
	}
	if want := []string{sm.TextReply()}; !slices.Equal(texts, want) {
		t.Fatalf("answers %q", texts)
	}
	if i, j := slices.IndexFunc(evs, func(ev provider.Event) bool { return ev.Kind == provider.EvResponse }),
		slices.IndexFunc(evs, func(ev provider.Event) bool { return ev.Kind == provider.EvProcessingFinished }); i > j {
		t.Fatalf("the answer came after the turn's end: %v", kinds(evs))
	}
	// The answer's call, then the compaction's: a provider of its own (not
	// OpenAI's) compacts with a model call of its own turn.
	if n := len(ofKind(evs, provider.EvUsage)); n != 2 {
		t.Fatalf("%d usage events", n)
	}
}

// Edge case (failed, recorded): a failed turn gives its error once, then
// processing_finished.
func TestEventsFailedTurn(t *testing.T) {
	m := newRecMapper()
	evs := replayInto(t, m, "failed", nil)
	failed := ofKind(evs, provider.EvFailed)
	if len(failed) != 1 || failed[0].Error.Code != "agent_error" || !strings.Contains(failed[0].Error.Text, "The scripted model refuses this prompt.") {
		t.Fatalf("errors %+v", failed)
	}
	k := kinds(evs)
	i := slices.Index(k, provider.EvFailed)
	if k[len(k)-1] != provider.EvProcessingFinished || i > len(k)-2 {
		t.Fatalf("events %v", k)
	}
	// The same turn without the error notification still says why.
	m2 := newRecMapper()
	m2.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
	out := m2.handle("turn/completed", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"failed","error":{"message":"boom"}}}`))
	if len(out) != 2 || out[0].Kind != provider.EvFailed || !reflect.DeepEqual(out[0].Error, texts.AgentError("boom")) || out[1].Kind != provider.EvProcessingFinished {
		t.Fatalf("events %+v", out)
	}
}

// The cached and cache-written tokens of a call are apart from the rest of
// its input: the first call of a real model (gpt-6-luna, Codex 0.175.0)
// gave 12947 input tokens, 12944 of them written to the cache, none read
// from it.
func TestEventsUsageSplitsTheCache(t *testing.T) {
	m := newRecMapper()
	m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
	evs := m.handle("thread/tokenUsage/updated", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","tokenUsage":{`+
		`"total":{"totalTokens":13010,"inputTokens":12947,"cachedInputTokens":0,"cacheWriteInputTokens":12944,"outputTokens":63,"reasoningOutputTokens":0},`+
		`"last":{"totalTokens":13010,"inputTokens":12947,"cachedInputTokens":0,"cacheWriteInputTokens":12944,"outputTokens":63,"reasoningOutputTokens":0},"modelContextWindow":258400}}`))
	if len(evs) != 1 || evs[0].Kind != provider.EvUsage {
		t.Fatalf("events %+v", evs)
	}
	if u := evs[0].Usage; u.Input != 3 || u.CacheCreate5m != 12944 || u.CacheRead != 0 || u.Output != 63 || *u.Context != 13010 {
		t.Fatalf("usage %+v", u)
	}
}

// Edge case: an error Codex retries does not end the turn; at most a
// notice.
func TestEventsErrorWillRetry(t *testing.T) {
	m := newRecMapper()
	m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
	out := m.handle("error", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","willRetry":true,"error":{"message":"stream disconnected, retrying"}}`))
	if len(out) != 1 || out[0].Kind != provider.EvNotification {
		t.Fatalf("events %+v", out)
	}
	if _, turn := m.activeTurn(); turn != "t1" {
		t.Fatal("the turn ended")
	}
}

// A retry after Codex's usage limit, its service's failure or no answer
// from it, known by its codexErrorInfo, is EvRetrying with that cause and
// the reset of the account's window used up; a cause only its words give,
// or none, stays a notice.
func TestEventsErrorWillRetryCause(t *testing.T) {
	for _, tc := range []struct {
		name  string
		error string
		kind  provider.EventKind
		cause provider.ExternalCause
		reset bool
	}{
		{"usage limit", `{"message":"You've hit your usage limit. Try again in 2 hours.","codexErrorInfo":"usageLimitExceeded"}`, provider.EvRetrying, provider.ExternalUsageLimit, true},
		{"rate limit by status", `{"message":"stream error","codexErrorInfo":{"httpConnectionFailed":{"httpStatusCode":429}}}`, provider.EvRetrying, provider.ExternalUsageLimit, true},
		{"service", `{"message":"overloaded","codexErrorInfo":"serverOverloaded"}`, provider.EvRetrying, provider.ExternalService, false},
		{"stream dropped", `{"message":"stream disconnected","codexErrorInfo":"responseStreamDisconnected"}`, provider.EvRetrying, provider.ExternalNetwork, false},
		{"no network", `{"message":"Reconnecting... waiting for network","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":null}}}`, provider.EvRetrying, provider.ExternalNetwork, false},
		{"credentials", `{"message":"unauthorized","codexErrorInfo":"unauthorized"}`, provider.EvNotification, "", false},
		{"words only", `{"message":"You've hit your usage limit."}`, provider.EvNotification, "", false},
		{"other", `{"message":"bad request","codexErrorInfo":"badRequest"}`, provider.EvNotification, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newRecMapper()
			reset := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
			m.handle("account/rateLimits/updated", json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":100,"resetsAt":`+reset+`}}}`))
			m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
			out := m.handle("error", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","willRetry":true,"error":`+tc.error+`}`))
			if len(out) != 1 || out[0].Kind != tc.kind || out[0].External != tc.cause || out[0].RetryAt.IsZero() == tc.reset {
				t.Fatalf("events %+v", out)
			}
			if _, turn := m.activeTurn(); turn != "t1" {
				t.Fatal("the turn ended")
			}
		})
	}
}

// Edge case (subagent, recorded): the notifications of another thread
// give no event of the session's own (the child's tools and answers stay
// out until subagents are mapped).
func TestEventsOtherThreadsIgnored(t *testing.T) {
	m := newRecMapper()
	evs := replayInto(t, m, "subagent", nil)
	if n := len(ofKind(evs, provider.EvProcessingStarted)); n != 1 {
		t.Fatalf("%d turns started: %v", n, kinds(evs))
	}
	m2 := newRecMapper()
	m2.reset("another-thread", "")
	if evs := replayInto(t, m2, "command_edit", nil); len(evs) != 0 {
		t.Fatalf("events of a thread not ours: %v", kinds(evs))
	}
}

// endOf is the kind of the last event of out, the turn's end (0 when out
// is empty).
func endOf(out []mapped) provider.EventKind {
	if len(out) == 0 {
		return 0
	}
	return out[len(out)-1].Kind
}

// turn/completed carries the turn's status. Status interrupted is the
// interrupted end, which does not put the session in «Needs you»; completed
// (the cancel came too late) stays a finished turn, and so does a turn
// the provider stopped itself with an error (a stalled model).
func TestEventsInterruptedEndIsApart(t *testing.T) {
	for _, c := range []struct {
		name, status string
		stalled      bool
		want         provider.EventKind
	}{
		{"interrupted", "interrupted", false, provider.EvTurnInterrupted},
		{"completed after the cancel", "completed", false, provider.EvProcessingFinished},
		{"stopped by the provider", "interrupted", true, provider.EvProcessingFinished},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newRecMapper()
			m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
			if c.stalled {
				m.markStopped("t1")
			}
			out := m.handle("turn/completed", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"`+c.status+`"}}`))
			if got := endOf(out); got != c.want {
				t.Fatalf("end %v, want %v: %+v", got, c.want, out)
			}
			for _, ev := range out[:len(out)-1] {
				if ev.Kind == provider.EvProcessingFinished || ev.Kind == provider.EvTurnInterrupted {
					t.Fatalf("two ends: %+v", out)
				}
			}
		})
	}
}

// A Cancel before turn/start names the turn sends nothing yet and ends
// nothing: the turn/started and the user message that follow do not end
// it, the user message names the turn to stop (takeStop, once), and its
// end is turn/completed interrupted, after the interrupt the handler sent.
func TestCancelBeforeTheTurnIdEndsAtTurnCompleted(t *testing.T) {
	m := newRecMapper()
	m.expect("p1", "c1", "hi")
	if _, turn, asked := m.cancel(); turn != "" || !asked {
		t.Fatalf("turn %q (asked %v) before turn/start answered", turn, asked)
	}
	for _, step := range []struct{ method, params, stop string }{
		{"turn/started", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`, ""},
		{"item/started", `{"threadId":"{{thread}}","turnId":"t1","item":{"type":"userMessage","id":"u1","clientId":"p1","content":[{"type":"text","text":"hi","text_elements":[]}]}}`, "t1"},
		{"item/completed", `{"threadId":"{{thread}}","turnId":"t1","item":{"type":"userMessage","id":"u1","clientId":"p1","content":[{"type":"text","text":"hi","text_elements":[]}]}}`, ""},
	} {
		for _, ev := range m.handle(step.method, json.RawMessage(step.params)) {
			if ev.Kind == provider.EvProcessingFinished || ev.Kind == provider.EvTurnInterrupted {
				t.Fatalf("%s ended the turn: %+v", step.method, ev)
			}
		}
		if stop := m.takeStop(); stop != step.stop {
			t.Fatalf("after %s the turn to stop is %q, want %q", step.method, stop, step.stop)
		}
	}
	out := m.handle("turn/completed", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"interrupted"}}`))
	if got := endOf(out); got != provider.EvTurnInterrupted {
		t.Fatalf("end %v, want interrupted: %+v", got, out)
	}
}

// The tools an interrupted turn left open are closed in the order they
// started, every time.
func TestEventsInterruptClosesToolsInOrder(t *testing.T) {
	many := []string{"c7", "c3", "c9", "c1", "c5", "c8", "c2", "c6"}
	for round, ids := range [][]string{{"c1"}, many, many, many, many, many} {
		m := newRecMapper()
		m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
		for _, id := range ids {
			m.handle("item/started", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"`+id+`","command":"sleep 9","cwd":"/work/proj","commandActions":[],"status":"inProgress"}}`))
		}
		out := m.handle("turn/completed", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"interrupted"}}`))
		if len(out) != len(ids)+1 || endOf(out) != provider.EvTurnInterrupted {
			t.Fatalf("round %d: events %+v", round, out)
		}
		for i, id := range ids {
			if ev := out[i]; ev.Kind != provider.EvToolFinished || ev.Success || ev.ToolUseID != id {
				t.Fatalf("round %d: event %d = %+v, want failed tool %s", round, i, ev, id)
			}
		}
	}
}

// files_modified of an edit and a rename, counted from their diffs.
func TestFilesOfChanges(t *testing.T) {
	m := newMapper(recDir, &agentkit.PromptIDs{})
	var item struct {
		Changes json.RawMessage `json:"changes"`
	}
	_ = json.Unmarshal([]byte(atRecDir(`{"changes":[
		{"path":"{{dir}}/a.go","kind":{"type":"update"},"diff":"@@ -1,2 +1,3 @@\n-old\n+new\n+more\n ctx\n"},
		{"path":"{{dir}}/b.go","kind":{"type":"update","move_path":"{{dir}}/c.go"},"diff":""},
		{"path":"{{dir}}/d.txt","kind":{"type":"delete"},"diff":"x\ny\n"}]}`)), &item)
	var fc []protocol.FileUpdateChange
	if err := json.Unmarshal(item.Changes, &fc); err != nil {
		t.Fatal(err)
	}
	files := m.files(fc)
	got, _ := json.Marshal(files)
	want := `[{"path":"a.go","status":"modified","additions":2,"deletions":1},{"path":"c.go","status":"renamed","additions":0,"deletions":0},{"path":"d.txt","status":"deleted","additions":0,"deletions":2}]`
	if string(got) != want {
		t.Fatalf("files %s", got)
	}
}

// A long session's mapper does not grow with its turns and
// tools: a finished tool is forgotten but for its id, and the ids kept
// are bounded (recentMax). A repeated completion still reports nothing.
func TestEventsMemoryBounded(t *testing.T) {
	m := newRecMapper()
	for i := range 2 * recentMax {
		turn, item := fmt.Sprintf("t%d", i), fmt.Sprintf("c%d", i)
		cmd := `{"threadId":"{{thread}}","turnId":"` + turn + `","item":{"type":"commandExecution","id":"` + item + `","command":"true","cwd":"/work/proj","commandActions":[],"status":"%s"}}`
		m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"`+turn+`","items":[],"status":"inProgress"}}`))
		m.handle("item/started", json.RawMessage(fmt.Sprintf(cmd, "inProgress")))
		m.handle("item/completed", json.RawMessage(fmt.Sprintf(cmd, "completed")))
		m.handle("turn/completed", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"`+turn+`","items":[],"status":"completed"}}`))
	}
	if m.turn.HasTools() || m.turns.Len() > recentMax {
		t.Fatalf("tools %d, turns %d", len(m.turn.Tools()), m.turns.Len())
	}
	last := fmt.Sprintf("c%d", 2*recentMax-1)
	again := `{"threadId":"{{thread}}","turnId":"x","item":{"type":"commandExecution","id":"` + last + `","command":"true","cwd":"/work/proj","commandActions":[],"status":"completed"}}`
	if out := m.handle("item/completed", json.RawMessage(again)); len(out) != 0 {
		t.Fatalf("a repeated completion reported %v", out)
	}
}

// An answer cut short (an interrupted turn, the thread left by /clear) is
// handed once, with what streamed, before the turn's end (interrupted, or
// processing_finished for /clear); its item's late completion hands
// nothing more.
func TestEventsCutAnswerHandedOnce(t *testing.T) {
	delta := func(m *mapper, d string) []mapped {
		return m.handle("item/agentMessage/delta", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","itemId":"a1","delta":"`+d+`"}`))
	}
	for _, end := range []string{"interrupted", "clear"} {
		t.Run(end, func(t *testing.T) {
			m := newRecMapper()
			m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
			for _, d := range []string{"One. ", "Two. ", "Thr"} {
				if out := delta(m, d); len(out) != 0 {
					t.Fatalf("a piece of the answer was handed: %+v", out)
				}
			}
			var out []mapped
			last := provider.EvTurnInterrupted
			if end == "clear" {
				out, last = m.endThread(), provider.EvProcessingFinished
			} else {
				out = m.handle("turn/completed", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"interrupted"}}`))
			}
			if len(out) != 2 || out[0].Kind != provider.EvResponse || out[0].ID != "a1" || out[0].Text != "One. Two. Thr" || out[1].Kind != last {
				t.Fatalf("events %+v", out)
			}
			late := m.handle("item/completed", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","item":{"type":"agentMessage","id":"a1","text":"One. Two. Three."}}`))
			if len(late) != 0 {
				t.Fatalf("the answer was handed again: %+v", late)
			}
		})
	}
}

// The server's end hands the answer still open, reports the approval the
// engine did not answer resolved, closed (nobody can answer it), then
// the error, and ends the turn (serverEnded, agentkit.ServerWatch.End).
func TestEventsServerEndClosesAnswer(t *testing.T) {
	m := newRecMapper()
	m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
	m.handle("item/agentMessage/delta", json.RawMessage(`{"threadId":"{{thread}}","turnId":"t1","itemId":"a1","delta":"Half"}`))
	m.ask("n:5", &approval{toolUseID: "c1"}, provider.Event{Kind: provider.EvPermissionRequested, ToolUseID: "c1"})
	m.ask("n:6", &approval{toolUseID: "c2"}, provider.Event{Kind: provider.EvPermissionRequested, ToolUseID: "c2"})
	m.answer("c2")
	failure := provider.Event{Kind: provider.EvFailed}
	evs := m.serverEnded(failure)
	if len(evs) != 4 || evs[0].Kind != provider.EvResponse || evs[0].Text != "Half" ||
		evs[1].Kind != provider.EvPermissionResolved || evs[1].ToolUseID != "c1" || evs[1].Resolution != provider.PermissionClosed ||
		evs[2].Kind != provider.EvFailed || evs[3].Kind != provider.EvProcessingFinished {
		t.Fatalf("events %+v", evs)
	}
	if evs := m.serverEnded(failure); len(evs) != 1 || evs[0].Kind != provider.EvFailed {
		t.Fatalf("handed twice: %+v", evs)
	}
}

// TestEventsRepliesAroundATool: text, a command and text again are two
// replies, each handed once, whole, in order around the command's events,
// under their items' ids.
func TestEventsRepliesAroundATool(t *testing.T) {
	m := newRecMapper()
	var out []mapped
	h := func(method, params string) { out = append(out, m.handle(method, json.RawMessage(params))...) }
	answer := func(id string, deltas ...string) {
		h("item/started", `{"threadId":"{{thread}}","turnId":"t1","item":{"type":"agentMessage","id":"`+id+`","text":""}}`)
		for _, d := range deltas {
			h("item/agentMessage/delta", `{"threadId":"{{thread}}","turnId":"t1","itemId":"`+id+`","delta":"`+d+`"}`)
		}
		h("item/completed", `{"threadId":"{{thread}}","turnId":"t1","item":{"type":"agentMessage","id":"`+id+`","text":"`+strings.Join(deltas, "")+`"}}`)
	}
	h("turn/started", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`)
	answer("a1", "Let me ", "look ", "first.")
	h("item/started", `{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"c1","command":"ls","cwd":"/work/proj","status":"inProgress"}}`)
	h("item/completed", `{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"c1","command":"ls","cwd":"/work/proj","status":"completed","exitCode":0,"aggregatedOutput":"main.go"}}`)
	answer("a2", "There is ", "one file.")
	h("turn/completed", `{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed"}}`)
	var got []string
	for _, ev := range out {
		switch ev.Kind {
		case provider.EvResponse:
			got = append(got, ev.ID+":"+ev.Text)
		case provider.EvToolStarted, provider.EvToolFinished, provider.EvProcessingFinished:
			got = append(got, strconv.Itoa(int(ev.Kind)))
		}
	}
	want := []string{"a1:Let me look first.", strconv.Itoa(int(provider.EvToolStarted)), strconv.Itoa(int(provider.EvToolFinished)), "a2:There is one file.", strconv.Itoa(int(provider.EvProcessingFinished))}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("events %q, want %q", got, want)
	}
}

// A steered prompt is reported once, whether 0.175.0's user message of
// the steer (its clientUserMessageId as clientId) comes before the
// steer's answer or after it.
func TestSteeredPromptReportedOnce(t *testing.T) {
	const item = `{"threadId":"{{thread}}","turnId":"t1","item":{"type":"userMessage","id":"u2","clientId":"koecode-steer","content":[{"type":"text","text":"also KOE","text_elements":[]}]}}`
	for _, itemFirst := range []bool{true, false} {
		m := newRecMapper()
		m.prompts.Put("koecode-steer", "m-2")
		m.handle("turn/started", json.RawMessage(`{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
		var got []mapped
		if itemFirst {
			got = append(got, m.handle("item/started", json.RawMessage(item))...)
		}
		got = append(got, m.steered("koecode-steer", "m-2", "also KOE")...)
		got = append(got, m.handle("item/started", json.RawMessage(item))...)
		got = append(got, m.handle("item/completed", json.RawMessage(item))...)
		n := 0
		for _, ev := range got {
			if ev.Kind == provider.EvPromptSubmitted {
				n++
				if ev.MessageID != "m-2" || ev.Text != "also KOE" {
					t.Fatalf("item first %v: %+v", itemFirst, ev.Event)
				}
			}
		}
		if n != 1 {
			t.Fatalf("item first %v: reported %d times", itemFirst, n)
		}
	}
}
