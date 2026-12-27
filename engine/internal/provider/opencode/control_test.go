// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// recHost is a provider.Host that records the prompts the provider looks
// up and answers them as the engine's provenance would: spoken, with extra
// context, and the client's message id set by the test.
type recHost struct {
	mu    sync.Mutex
	ids   map[string]string // text → client message id
	calls []string
}

const testExtra = "Sent by the plan."

func (h *recHost) PromptSubmitted(_, text string) provider.PromptContext {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, text)
	id, ok := h.ids[text]
	if !ok {
		return provider.PromptContext{}
	}
	return provider.PromptContext{Voice: true, Language: "es", Extra: testExtra, MessageID: id}
}

// PromptSent answers a prompt the provider sends as the text it carries.
func (h *recHost) PromptSent(sessionID string, p provider.Prompt) provider.PromptContext {
	return h.PromptSubmitted(sessionID, p.Text)
}

func (h *recHost) ToolUse(string, provider.ToolRequest) provider.ToolDecision {
	return provider.ToolDecision{}
}

func (h *recHost) expect(text, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ids == nil {
		h.ids = map[string]string{}
	}
	h.ids[text] = id
}

// wantSystem is the system context of recHost's prompts.
var wantSystem = agenttext.VoiceModeContext("Spanish") + "\n\n" + testExtra

// driven is a recording played through the session's control methods.
type driven struct {
	r    *rig
	s    *session
	host *recHost
	id   string
	want *replayed
	live []provider.Event
	// clientIDs are the client's message ids of the prompts sent.
	clientIDs []string
}

// drive opens a session on the fake server replaying name and plays each
// recorded request through what the engine calls (SendPrompt,
// AnswerPermission, AnswerQuestion, Cancel), reading the events of each
// step.
func drive(t *testing.T, name string) *driven {
	t.Helper()
	d := &driven{want: replayRecording(t, name), host: &recHost{}}
	d.r = newRig(t, script.EnvRecording+"="+name)
	d.r.host = d.host
	s, err := d.r.open("S-ctl-"+name, provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	d.s = s
	if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvStarted {
		t.Fatalf("first event %+v", ev)
	}
	d.id = s.AgentSessionID()
	ctx := testutil.Context(t, 20*time.Second)
	for i, step := range d.want.rec.Steps {
		if i > 0 {
			d.control(t, ctx, i, step.Request)
		}
		for range d.want.steps[i] {
			d.live = append(d.live, providertest.NextEvent(t, s))
		}
	}
	select {
	case ev := <-s.Events():
		t.Errorf("an event more: %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
	return d
}

// control makes the engine's call that sends the recorded request req.
func (d *driven) control(t *testing.T, ctx context.Context, i int, req recordings.Line) {
	t.Helper()
	s := d.s
	_, rest, _ := strings.Cut(req.Path, "/api/session/"+recordings.Session+"/")
	parts := strings.Split(rest, "/")
	var err error
	switch {
	case rest == "prompt":
		var body promptBody
		if err := json.Unmarshal(req.Body, &body); err != nil {
			t.Fatal(err)
		}
		cid := "client-" + strconv.Itoa(i)
		d.clientIDs = append(d.clientIDs, cid)
		d.host.expect(body.Text, cid)
		err = s.SendPrompt(ctx, provider.Prompt{Text: body.Text, Voice: true, MessageID: cid})
	case rest == "compact":
		err = s.SendPrompt(ctx, provider.Prompt{Text: "/compact"})
	case rest == "interrupt":
		err = s.Cancel(ctx)
	case parts[0] == "permission" && len(parts) == 3 && parts[2] == "reply":
		shown := d.pending(t, parts[1])
		var body struct{ Decision string }
		_ = json.Unmarshal(req.Body, &body)
		err = s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: body.Decision != replyReject, Always: body.Decision == replyAlways, ToolUseID: shown.ID})
	case parts[0] == "form" && req.Method == http.MethodPost:
		shown := d.pending(t, parts[1])
		var body struct{ Answer map[string]string }
		_ = json.Unmarshal(req.Body, &body)
		for k, f := range shown.Fields {
			opt := slices.IndexFunc(f.Options, func(o formOption) bool { return o.Value == body.Answer[f.Key] })
			last := k == len(shown.Fields)-1
			if err = s.AnswerQuestion(ctx, provider.QuestionAnswer{Option: opt, Submit: last && len(shown.Fields) > 1, ToolUseID: shown.ID}); err != nil {
				break
			}
		}
	case parts[0] == "form" && req.Method == http.MethodDelete:
		err = s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: d.pending(t, parts[1]).ID})
	default:
		t.Fatalf("step %d: no engine call for %s %s", i, req.Method, req.Path)
	}
	if err != nil {
		t.Fatalf("step %d %s: %v", i, req.Path, err)
	}
}

// pending is the request the session shows, which must be id.
func (d *driven) pending(t *testing.T, id string) Request {
	t.Helper()
	req, ok := shown(d.s.mapper)
	if !ok || req.ID != id {
		t.Fatalf("pending request %+v (%v), want %s", req, ok, id)
	}
	return req
}

// posts are the control requests the fake server got (all but GETs and
// the session's creation), the prompts' synthetic context apart.
func (d *driven) posts(t *testing.T) (posts, synthetic []script.Request) {
	for _, req := range script.ReadLog(t, d.r.log) {
		switch {
		case req.Method == http.MethodGet || req.Path == "/api/session":
		case strings.HasSuffix(req.Path, "/synthetic"):
			synthetic = append(synthetic, req)
		default:
			posts = append(posts, req)
		}
	}
	return posts, synthetic
}

var messageIDPattern = regexp.MustCompile(`^msg_[0-9a-f]{12}[0-9A-Za-z]{14}$`)

// TestControlRecordings: every recording played through the engine's calls
// sends what the recorder sent (the prompt with its text as it is, the
// permission reply, all of a question's answers at once, the form's
// cancel, the interrupt, the compaction), plus the prompt's own message id,
// and its context as a synthetic message before it; the events are those
// of the recording, the prompt's carrying the client's message id.
func TestControlRecordings(t *testing.T) {
	for _, name := range recordings.Names() {
		t.Run(name, func(t *testing.T) {
			d := drive(t, name)
			if g, w := strings.Join(facts(d.live), "\n"), strings.Join(facts(d.want.all()), "\n"); g != w {
				t.Errorf("events:\n%s\nwant:\n%s", g, w)
			}
			var want []recordings.Line
			for _, step := range d.want.rec.Steps[1:] {
				want = append(want, step.Request)
			}
			got, synthetic := d.posts(t)
			if len(got) != len(want) {
				t.Fatalf("%d control requests, want %d: %+v", len(got), len(want), got)
			}
			prompts := 0
			for i, req := range got {
				w := want[i]
				if path := strings.ReplaceAll(w.Path, recordings.Session, d.id); req.Path != path || req.Method != w.Method || req.Status/100 != 2 {
					t.Errorf("request %d: %s %s %d, want %s %s", i, req.Method, req.Path, req.Status, w.Method, path)
					continue
				}
				if !strings.HasSuffix(req.Path, "/prompt") {
					if !jsonEqual(req.Body, w.Body) {
						t.Errorf("%s body %s, want %s", req.Path, req.Body, w.Body)
					}
					continue
				}
				prompts++
				var body, wbody promptBody
				_ = json.Unmarshal(req.Body, &body)
				_ = json.Unmarshal(w.Body, &wbody)
				if !messageIDPattern.MatchString(body.ID) || body.Text != wbody.Text || body.Delivery != deliverySteer {
					t.Errorf("prompt %+v, want the text of %+v with an id", body, wbody)
				}
			}
			// Each prompt's context went before it, as a synthetic message
			// that does not start the agent.
			if len(synthetic) != prompts {
				t.Fatalf("%d synthetic messages for %d prompts", len(synthetic), prompts)
			}
			for _, req := range synthetic {
				var body promptBody
				_ = json.Unmarshal(req.Body, &body)
				if body.Text != wantSystem || body.Resume == nil || *body.Resume || body.Description != contextDescription {
					t.Errorf("synthetic %s", req.Body)
				}
			}
			var ids []string
			for _, ev := range d.live {
				if ev.Kind == provider.EvPromptSubmitted {
					ids = append(ids, ev.MessageID)
				}
			}
			if !slices.Equal(ids, d.clientIDs) {
				t.Errorf("prompts submitted with ids %q, want %q", ids, d.clientIDs)
			}
			// The provenance was looked up once per prompt, when it went.
			if len(d.host.calls) != len(d.clientIDs) {
				t.Errorf("provenance looked up for %q", d.host.calls)
			}
		})
	}
}

// jsonEqual compares two JSON bodies; an absent body is null.
func jsonEqual(a, b json.RawMessage) bool {
	norm := func(r json.RawMessage) string {
		if len(bytes.TrimSpace(r)) == 0 {
			return "null"
		}
		var v any
		if json.Unmarshal(r, &v) != nil {
			return string(r)
		}
		out, _ := json.Marshal(v)
		return string(out)
	}
	return norm(a) == norm(b)
}

// TestHistoryRecordings: after each recording, the history read
// from GET /api/session/:id/message has the items the live chat made, with
// the same ids: the prompt by the client's message id, each reply by its
// message and ordinal and each tool call by its message and call, in the
// state it ended in.
func TestHistoryRecordings(t *testing.T) {
	for _, name := range recordings.Names() {
		t.Run(name, func(t *testing.T) {
			d := drive(t, name)
			items, err := d.s.History(testutil.Context(t, 10*time.Second))
			if err != nil {
				t.Fatal(err)
			}
			var want, got []string
			states := map[string]koewire.ChatToolState{}
			for _, ev := range d.live {
				if ev.SubagentID != "" {
					continue
				}
				switch ev.Kind {
				case provider.EvPromptSubmitted:
					want = append(want, "user "+ev.MessageID+" "+ev.Text)
				case provider.EvResponse:
					item := "assistant " + ev.ID
					if !slices.Contains(want, item) {
						want = append(want, item)
					}
				case provider.EvToolStarted:
					want = append(want, "tool "+ev.ToolUseID+" "+ev.Tool)
					states[ev.ToolUseID] = koewire.ChatToolStateRunning
				case provider.EvToolFinished:
					states[ev.ToolUseID] = map[bool]koewire.ChatToolState{true: koewire.ChatToolStateSucceeded, false: koewire.ChatToolStateFailed}[ev.Success]
				}
			}
			for _, it := range items {
				if it.SessionID != "S-ctl-"+name || it.Ts == 0 {
					t.Errorf("item %s of session %q at %d", it.ID, it.SessionID, it.Ts)
				}
				switch it.Kind {
				case koewire.ChatItemKindUser:
					got = append(got, "user "+it.ID+" "+it.User.Text)
				case koewire.ChatItemKindAssistant:
					got = append(got, "assistant "+it.ID)
				case koewire.ChatItemKindTool:
					got = append(got, "tool "+it.ID+" "+it.Tool.Name)
					if it.Tool.ToolUseID != it.ID || it.Tool.State != states[it.ID] {
						t.Errorf("tool %s: %+v, want state %s", it.ID, it.Tool, states[it.ID])
					}
				default:
					t.Errorf("item of kind %s", it.Kind)
				}
			}
			// A reply's id is named live while it streams: compare the set of
			// items in order of the history.
			if g, w := strings.Join(got, "\n"), strings.Join(want, "\n"); g != w {
				t.Errorf("history:\n%s\nlive:\n%s", g, w)
			}
		})
	}
}

// TestClear: /clear makes a new OpenCode session on the same
// server, stops the old one's turn and ends its conversation; the new one
// starts empty and is the one the session follows.
func TestClear(t *testing.T) {
	r := newRig(t)
	s, err := r.open("S-clear", provider.SessionConfig{Model: "scripted/model"})
	if err != nil {
		t.Fatal(err)
	}
	providertest.NextEvent(t, s)
	old := s.AgentSessionID()
	ctx := testutil.Context(t, 10*time.Second)
	if err := s.SendPrompt(ctx, provider.Prompt{Text: " /clear\n", MessageID: "m1"}); err != nil {
		t.Fatal(err)
	}
	ended, started := providertest.NextEvent(t, s), providertest.NextEvent(t, s)
	if ended.Kind != provider.EvEnded || ended.Reason != "clear" || ended.AgentSessionID != old {
		t.Errorf("ended %+v", ended)
	}
	id := s.AgentSessionID()
	if id == old || id == "" {
		t.Fatalf("session after /clear %q (was %q)", id, old)
	}
	if started.Kind != provider.EvStarted || started.Source != "clear" || started.AgentSessionID != id || started.Model != "scripted/model" {
		t.Errorf("started %+v", started)
	}
	if s.mapper.Root() != id {
		t.Errorf("events followed for %s", s.mapper.Root())
	}
	var creates, aborts int
	for _, req := range script.ReadLog(t, r.log) {
		switch {
		case req.Method == http.MethodPost && req.Path == "/api/session":
			creates++
		case req.Method == http.MethodPost && req.Path == "/api/session/"+old+"/interrupt":
			aborts++
		case strings.HasSuffix(req.Path, "/prompt"):
			t.Errorf("/clear posted as a prompt")
		}
	}
	if creates != 2 || aborts != 1 {
		t.Errorf("%d sessions created, %d aborts of the old one", creates, aborts)
	}
	items, err := s.History(ctx)
	if err != nil || len(items) != 0 {
		t.Errorf("history after /clear: %v %v", items, err)
	}
	// A prompt now goes to the new session.
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	log := script.ReadLog(t, r.log)
	if last := log[len(log)-1]; last.Path != "/api/session/"+id+"/prompt" {
		t.Errorf("prompt after /clear went to %s", last.Path)
	}
}

// shown is the request the session shows (the first one open), as the
// engine names it in its answers.
func shown(m *mapper) (Request, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.requests.Head(); e != nil {
		return e.Value, true
	}
	return Request{}, false
}

// fakeAPI is an httptest server for one session: it records the requests
// and answers true.
type fakeAPI struct {
	mu   sync.Mutex
	reqs []string
}

func (f *fakeAPI) session(t *testing.T, cfg provider.SessionConfig) *session {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(b)))
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	t.Cleanup(ts.Close)
	s := newSession(cfg, provider.AllowAll{}, &server{client: &client{Base: ts.URL}}, &agentkit.PromptIDs{})
	s.SetAgentSessionID(testRoot)
	s.mapper.Reset(testRoot)
	t.Cleanup(func() { s.EndContext() })
	return s
}

func (f *fakeAPI) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reqs...)
}

// questionData is a form.created of a question form: one field per
// question, its options as values.
func questionData(id string, questions ...[]string) map[string]any {
	var fields []map[string]any
	for i, q := range questions {
		var opts []map[string]string
		for _, o := range q[1:] {
			opts = append(opts, map[string]string{"value": o, "label": o})
		}
		fields = append(fields, map[string]any{"key": fmt.Sprintf("q%d", i), "type": "string", "title": "", "description": q[0], "options": opts})
	}
	return map[string]any{"form": map[string]any{"id": id, "sessionID": testRoot, "title": "Question",
		"metadata": map[string]any{"kind": "question", "tool": map[string]any{"messageID": "msg_q", "id": "call_q"}}, "fields": fields}}
}

// TestAnswerQuestionCollectsAll: a form with several questions is
// answered once, with every answer by its field, after the engine gave the
// last one; an option the question does not have is invalid.
func TestAnswerQuestionCollectsAll(t *testing.T) {
	f := &fakeAPI{}
	s := f.session(t, provider.SessionConfig{})
	s.mapper.Handle(event(t, evFormCreated, questionData("frm_1", []string{"Color?", "Red", "Blue"}, []string{"Size?", "S", "M", "L"})))
	ctx := testutil.Context(t, 5*time.Second)
	if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{Option: 1, ToolUseID: "frm_1"}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("answered before the last question: %v", f.requests())
	}
	if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{Option: 3, Submit: true, ToolUseID: "frm_1"}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Errorf("option out of range: %v", err)
	}
	if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{Option: 2, Submit: true, ToolUseID: "frm_1"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /api/session/" + testRoot + `/form/frm_1/reply {"answer":{"q0":"Blue","q1":"L"}}`}
	if got := f.requests(); !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
	// A grant on an open question is not an answer.
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: "frm_1"}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Errorf("allow on a question: %v", err)
	}
}

// TestAnswerPermission: allow, always and deny reply once, always and
// reject to the request the answer names; Claude's per-option answers are
// invalid and send nothing; with nothing open, an answer naming none or a
// request no longer open sends nothing (ErrNotPending).
func TestAnswerPermission(t *testing.T) {
	f := &fakeAPI{}
	s := f.session(t, provider.SessionConfig{})
	ctx := testutil.Context(t, 5*time.Second)
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: "per_1"}); !errors.Is(err, provider.ErrNotPending) || len(f.requests()) != 0 {
		t.Fatalf("answer with nothing open: %v %v", err, f.requests())
	}
	if evs := ask(t, s.mapper, "per_1"); len(evs) != 1 || evs[0].ToolUseID != "per_1" || evs[0].Permission.Text != "echo per_1" {
		t.Fatalf("first permission: %+v", evs)
	}
	opt := 0
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, Option: &opt, ToolUseID: "per_1"}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Errorf("per-option answer: %v", err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Errorf("answer naming no request: %v", err)
	}
	for _, a := range []provider.PermissionAnswer{{Granted: true}, {Granted: true, Always: true}, {}} {
		a.ToolUseID = "per_1"
		if err := s.AnswerPermission(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: "per_gone"}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer to a request no longer open: %v", err)
	}
	path := "POST /api/session/" + testRoot + "/permission/per_1/reply "
	want := []string{path + `{"decision":"once"}`, path + `{"decision":"always"}`, path + `{"decision":"reject"}`}
	if got := f.requests(); !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
}

// ask reports permission id of our session, its tool call not seen, to m.
func ask(t *testing.T, m *mapper, id string) []provider.Event {
	return m.Handle(event(t, evPermissionAsked, map[string]any{"id": id, "sessionID": testRoot, "action": "shell",
		"resources": []string{"echo " + id}, "save": []string{"echo *"}}))
}

// replied is OpenCode's permission.replied of request id.
func replied(t *testing.T, id, reply string) []byte {
	return event(t, evPermissionReplied, map[string]any{"requestID": id, "sessionID": testRoot, "reply": reply})
}

// TestParallelPermissionsAnsweredByID: each permission is reported when
// asked, and an answer naming the second reaches OpenCode while the first
// stays open.
func TestParallelPermissionsAnsweredByID(t *testing.T) {
	f := &fakeAPI{}
	s := f.session(t, provider.SessionConfig{})
	ctx := testutil.Context(t, 5*time.Second)
	for _, id := range []string{"per_1", "per_2"} {
		if evs := ask(t, s.mapper, id); len(evs) != 1 || evs[0].Kind != provider.EvPermissionRequested || evs[0].ToolUseID != id {
			t.Fatalf("permission %s: %+v", id, evs)
		}
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: "per_2"}); err != nil {
		t.Fatal(err)
	}
	if got, want := f.requests(), []string{"POST /api/session/" + testRoot + `/permission/per_2/reply {"decision":"once"}`}; !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
	evs := s.mapper.Handle(replied(t, "per_2", "once"))
	if len(evs) != 1 || evs[0].Kind != provider.EvPermissionResolved || evs[0].ToolUseID != "per_2" || evs[0].Resolution != provider.PermissionGranted {
		t.Errorf("events of the reply: %+v", evs)
	}
	if _, open := s.mapper.Open("per_2"); open {
		t.Error("per_2 still open after its reply")
	}
	if req, open := s.mapper.Open("per_1"); !open || req.ID != "per_1" {
		t.Errorf("per_1 not open after per_2's reply: %+v", req)
	}
}

// TestRepliedReportsResolved: every reply, here or from OpenCode's own
// terminal, reports EvPermissionResolved for its request; a form's reply
// and cancel too, the cancel refusing its tool.
func TestRepliedReportsResolved(t *testing.T) {
	m := newMapper(testRoot, testDir, nil)
	ask(t, m, "per_1")
	ask(t, m, "per_2")
	m.Handle(event(t, evFormCreated, questionData("frm_1", []string{"Color?", "Red"})))
	m.Handle(event(t, evFormCreated, questionData("frm_2", []string{"Color?", "Red"})))
	cases := []struct {
		ev      []byte
		id      string
		outcome provider.PermissionOutcome
	}{
		// per_2 is not the oldest: answered from OpenCode's terminal.
		{replied(t, "per_2", "always"), "per_2", provider.PermissionGranted},
		{replied(t, "per_1", "once"), "per_1", provider.PermissionGranted},
		{event(t, evFormReplied, map[string]any{"id": "frm_2", "sessionID": testRoot, "answer": map[string]any{"q0": "Red"}}), "frm_2", provider.PermissionGranted},
	}
	for _, c := range cases {
		evs := m.Handle(c.ev)
		if len(evs) != 1 || evs[0].Kind != provider.EvPermissionResolved || evs[0].ToolUseID != c.id || evs[0].Resolution != c.outcome {
			t.Errorf("%s: %+v", c.id, evs)
		}
	}
	evs := m.Handle(event(t, evFormCancelled, map[string]any{"id": "frm_1", "sessionID": testRoot}))
	if len(evs) != 2 || evs[0].Kind != provider.EvPermissionResolved || evs[0].ToolUseID != "frm_1" || evs[0].Resolution != provider.PermissionDenied ||
		evs[1].Kind != provider.EvToolRejected || evs[1].ToolUseID != "msg_q/call_q" {
		t.Errorf("form cancelled: %+v", evs)
	}
	if evs := m.Handle(replied(t, "per_1", "once")); len(evs) != 0 {
		t.Errorf("a reply to a closed request reported again: %+v", evs)
	}
}

// TestRejectClosesTheSessionsPermissions: OpenCode drops every open
// permission of a session with the one rejected, with no reply of theirs:
// each is reported resolved, denied, the tool rejected once, and a
// question still open stays open.
func TestRejectClosesTheSessionsPermissions(t *testing.T) {
	m := newMapper(testRoot, testDir, nil)
	ask(t, m, "per_1")
	ask(t, m, "per_2")
	m.Handle(event(t, evFormCreated, questionData("frm_1", []string{"Color?", "Red"})))
	evs := m.Handle(replied(t, "per_1", "reject"))
	if len(evs) != 3 ||
		evs[0].Kind != provider.EvPermissionResolved || evs[0].ToolUseID != "per_1" || evs[0].Resolution != provider.PermissionDenied ||
		evs[1].Kind != provider.EvPermissionResolved || evs[1].ToolUseID != "per_2" || evs[1].Resolution != provider.PermissionDenied ||
		evs[2].Kind != provider.EvToolRejected || evs[2].ToolUseID != "" {
		t.Fatalf("events of the reject: %+v", evs)
	}
	if evs := m.Handle(replied(t, "per_2", "reject")); len(evs) != 0 {
		t.Errorf("the second reject reported again: %+v", evs)
	}
	if req, _ := shown(m); req.ID != "frm_1" {
		t.Errorf("open request %+v", req)
	}
}

// TestCancelAndCompact: Cancel interrupts the session's turn (one /compact
// asked for too); with none it sends nothing (ErrNoTurn). /compact takes
// no instructions.
func TestCancelAndCompact(t *testing.T) {
	f := &fakeAPI{}
	s := f.session(t, provider.SessionConfig{Model: "anthropic/claude-x"})
	ctx := testutil.Context(t, 5*time.Second)
	if err := s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("cancel with no turn: %v", err)
	}
	if err := s.SendPrompt(ctx, provider.Prompt{Text: "/compact keep the plan"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"POST /api/session/" + testRoot + "/compact {}",
		"POST /api/session/" + testRoot + "/interrupt ",
	}
	if got := f.requests(); !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
	// The turn's end: nothing left to stop.
	s.mapper.Handle(event(t, evExecutionStarted, map[string]any{"sessionID": testRoot}))
	s.mapper.Handle(event(t, evExecutionInterrupted, map[string]any{"sessionID": testRoot, "reason": "user"}))
	if err := s.Cancel(ctx); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatalf("cancel after the turn's end: %v", err)
	}
}

// TestPromptTypedInTerminal: a user message the engine did not send
// (typed in OpenCode's own terminal) is looked up in the engine's
// provenance when it arrives, and carries what it answers; when the engine
// does not know it, it carries its own message id, as the history names
// it, so the live chat shows it.
func TestPromptTypedInTerminal(t *testing.T) {
	h := &recHost{}
	h.expect("typed", "")
	s := newSession(provider.SessionConfig{SessionID: "S1"}, h, &server{client: &client{}}, &agentkit.PromptIDs{})
	s.Prompts.Put("msg_sent", "client-1")
	ev := provider.Event{Kind: provider.EvPromptSubmitted, ID: "msg_sent", Text: "sent"}
	s.ResolvePromptID(&ev, ev.ID)
	if ev.MessageID != "client-1" || len(h.calls) != 0 {
		t.Errorf("prompt sent by the engine: %+v, provenance %q", ev, h.calls)
	}
	ev = provider.Event{Kind: provider.EvPromptSubmitted, ID: "msg_typed", Text: "typed"}
	s.ResolvePromptID(&ev, ev.ID)
	if ev.MessageID != "msg_typed" || !slices.Equal(h.calls, []string{"typed"}) {
		t.Errorf("prompt typed: %+v, provenance %q", ev, h.calls)
	}
}

// TestMessageIDs: the provider's message ids have OpenCode's layout and
// clock (a recorded id and its creation time), and grow.
func TestMessageIDs(t *testing.T) {
	if id := newID("msg", time.UnixMilli(1796857135813)); !strings.HasPrefix(id, "msg_25d0802c5") || !messageIDPattern.MatchString(id) {
		t.Errorf("id %q, want the layout of msg_25d0802c50019e8tI0QXh6zBGB", id)
	}
	prev := ""
	for range 100 {
		id := NewMessageID()
		if id[:16] <= prev {
			t.Fatalf("%q after %q", id, prev)
		}
		prev = id[:16]
	}
}

// questionHost is a host that adds context to an answered question.
type questionHost struct {
	provider.AllowAll
	got map[string]string
}

func (h *questionHost) QuestionAnswered(_ string, answers map[string]string) string {
	h.got = answers
	return "Note from KoeCode: Koe answered."
}

// TestAnswerQuestionCarriesContext: the host's context for an answered
// question (Koe answered for the user) reaches the agent with the answer,
// after the last question's option.
func TestAnswerQuestionCarriesContext(t *testing.T) {
	f := &fakeAPI{}
	s := f.session(t, provider.SessionConfig{SessionID: "s1"})
	h := &questionHost{}
	s.Host = h
	s.mapper.Handle(event(t, evFormCreated, questionData("frm_1", []string{"Color?", "Red", "Blue"})))
	ctx := testutil.Context(t, 5*time.Second)
	if err := s.AnswerQuestion(ctx, provider.QuestionAnswer{Option: 0, ToolUseID: "frm_1"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /api/session/" + testRoot + `/form/frm_1/reply {"answer":{"q0":"Red\nNote from KoeCode: Koe answered."}}`}
	if got := f.requests(); !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
	if h.got["Color?"] != "Red" {
		t.Errorf("host got %v", h.got)
	}
}

// TestTwoRequestsOfOneToolCall: one tool call that asks twice in a row
// (external_directory, then edit) reports each request by OpenCode's own
// request id, the call kept as its ToolCallID: once the first is answered
// and the second is open, an answer naming the first is refused and sends
// nothing.
func TestTwoRequestsOfOneToolCall(t *testing.T) {
	f := &fakeAPI{}
	s := f.session(t, provider.SessionConfig{})
	ctx := testutil.Context(t, 5*time.Second)
	s.mapper.Handle(event(t, evToolInputStarted, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_r", "id": "call_1", "name": "edit"}))
	s.mapper.Handle(event(t, evToolCalled, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_r", "id": "call_1",
		"input": map[string]any{"path": "/outside/a.txt"}}))
	asked := func(id, action string) provider.Event {
		t.Helper()
		evs := s.mapper.Handle(event(t, evPermissionAsked, map[string]any{"id": id, "sessionID": testRoot, "action": action,
			"resources": []string{"/outside/a.txt"}, "source": map[string]any{"type": "tool", "messageID": "msg_r", "id": "call_1"}}))
		if len(evs) == 0 || evs[len(evs)-1].Kind != provider.EvPermissionRequested {
			t.Fatalf("permission %s: %+v", id, evs)
		}
		return evs[len(evs)-1]
	}
	first := asked("per_1", "external_directory")
	if first.ToolUseID != "per_1" || first.ToolCallID != "msg_r/call_1" || first.Tool != "edit" {
		t.Fatalf("first request %+v, want per_1 about the edit", first)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: "per_1"}); err != nil {
		t.Fatal(err)
	}
	s.mapper.Handle(replied(t, "per_1", "once"))
	second := asked("per_2", "edit")
	if second.ToolUseID != "per_2" || second.ToolCallID != "msg_r/call_1" {
		t.Fatalf("second request %+v, want per_2 about the edit", second)
	}
	// A second client's late answer to the first.
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true, ToolUseID: "per_1"}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("late answer to per_1 with per_2 open: %v, want ErrNotPending", err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "per_2"}); err != nil {
		t.Fatal(err)
	}
	path := "POST /api/session/" + testRoot + "/permission/"
	if got, want := f.requests(), []string{path + `per_1/reply {"decision":"once"}`, path + `per_2/reply {"decision":"reject"}`}; !slices.Equal(got, want) {
		t.Errorf("requests %q, want %q", got, want)
	}
}
