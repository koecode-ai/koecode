// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode_test

// End to end through the engine's session API: a
// session.Manager whose only provider is OpenCode, with the fake server
// replaying a recording of the real one. The tests make the calls the
// protocol's handlers make (Create, SendPrompt, AnswerPermission,
// AnswerQuestion, Cancel, ChatHistory, Close) and read the published
// session and chat, as a client would.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/termtest"
	"koecode.ai/engine/internal/wire/koewire"
)

// engineRig is a Manager running OpenCode sessions on the fake server.
type engineRig struct {
	m   *session.Manager
	cwd string
	log string
	// dataDir is the fake server's XDG_DATA_HOME.
	dataDir string
	// start makes a Manager on the rig's state, as a new run of the engine.
	start func() *session.Manager
}

// newEngineRig replays recording ("" for none) with env added to the fake's
// environment.
func newEngineRig(t *testing.T, recording string, env ...string) *engineRig {
	t.Helper()
	// Without symbolic links: an OpenCode agent gets its folders by their
	// real path (session.RealPath, TestOpenCodeFoldersByRealPath).
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &engineRig{cwd: filepath.Join(base, "proj"), dataDir: filepath.Join(base, "data")}
	state := filepath.Join(base, "state")
	for _, d := range []string{state, r.cwd} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	opts, log := fakeprovider.Options(t, recording, append([]string{"XDG_DATA_HOME=" + r.dataDir}, env...)...)
	r.log = log
	r.start = func() *session.Manager {
		p := opencode.New(opts)
		m, err := session.NewManager(session.Config{StateDir: state, Providers: []provider.Provider{p}, Grace: 2 * time.Second,
			UnwatchedGrace: termtest.UnwatchedGrace})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
		return m
	}
	r.m = r.start()
	return r
}

// create makes an OpenCode session with the test model and checks what
// the engine publishes of it.
func (r *engineRig) create(t *testing.T, ctx context.Context) string {
	t.Helper()
	rec, err := r.m.Create(ctx, session.CreateRequest{Name: "OC", Cwd: r.cwd, Provider: koewire.AgentProviderOpencode, Model: fakeprovider.Model})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	if rec.AgentSessionID == "" || rec.Model != fakeprovider.Model {
		t.Errorf("saved record %+v: no OpenCode session or model", rec)
	}
	s := r.wait(t, id, "running and idle with the model", func(s koewire.Session) bool {
		return s.Status == koewire.SessionStatusRunning && s.Activity == koewire.SessionActivityIdle && s.Model != nil
	})
	if *s.Model != fakeprovider.Model || s.Provider == nil || *s.Provider != koewire.AgentProviderOpencode {
		t.Errorf("session model %v provider %v", *s.Model, s.Provider)
	}
	want := []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging, koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAgentTerminal,
		koewire.ProviderCapabilityPermissionModeSwitch}
	if !slices.Equal(s.ProviderCapabilities, want) {
		t.Errorf("capabilities %v, want %v", s.ProviderCapabilities, want)
	}
	return id
}

// prompt sends text as a device's prompt with the client's message id.
func (r *engineRig) prompt(t *testing.T, ctx context.Context, id, text, messageID string) {
	t.Helper()
	err := r.m.SendPrompt(ctx, id, session.Prompt{Text: text, MessageID: messageID, Origin: provenance.Device("iphone-1", "iPhone"), DeviceName: "iPhone"})
	if err != nil {
		t.Fatal(err)
	}
}

// wait polls the published session until ok.
func (r *engineRig) wait(t *testing.T, id, what string, ok func(koewire.Session) bool) koewire.Session {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s, found := r.m.Session(id)
		if found && ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("session never %s: %+v", what, s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func idle(s koewire.Session) bool {
	return s.Activity == koewire.SessionActivityIdle && s.PendingPermission == nil
}

// chat is the session's whole chat (chat.history).
func (r *engineRig) chat(t *testing.T, ctx context.Context, id string) []koewire.ChatItem {
	t.Helper()
	page, err := r.m.ChatHistory(ctx, id, "", "", 500)
	if err != nil {
		t.Fatal(err)
	}
	return page.Items
}

func findTool(items []koewire.ChatItem, name string) *koewire.ChatTool {
	for _, it := range items {
		if it.Tool != nil && it.Tool.Name == name {
			return it.Tool
		}
	}
	return nil
}

func findUser(items []koewire.ChatItem, text string) *koewire.ChatItem {
	for i, it := range items {
		if it.User != nil && it.User.Text == text {
			return &items[i]
		}
	}
	return nil
}

func hasAssistant(items []koewire.ChatItem) bool {
	return slices.ContainsFunc(items, func(it koewire.ChatItem) bool { return it.Assistant != nil && it.Assistant.Text != "" })
}

// posted reports whether the fake server got a POST whose path ends in
// suffix, and the server's address.
func (r *engineRig) posted(t *testing.T, suffix string) (bool, string) {
	t.Helper()
	var ok bool
	var addr string
	for _, req := range script.ReadLog(t, r.log) {
		addr = req.Host
		if req.Method == http.MethodPost && strings.HasSuffix(req.Path, suffix) {
			ok = true
		}
	}
	return ok, addr
}

// closeAndCheckPorts stops the session and checks its server no longer
// listens: the session is stopped once its server process ended, so one
// dial then is refused.
func (r *engineRig) closeAndCheckPorts(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	_, addr := r.posted(t, "")
	if addr == "" {
		t.Fatal("the fake server logged no address")
	}
	if err := r.m.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	r.wait(t, id, "stopped", func(s koewire.Session) bool { return s.Status == koewire.SessionStatusStopped })
	if conn, err := net.Dial("tcp", addr); err == nil {
		conn.Close()
		t.Fatalf("%s still listening after the session stopped", addr)
	}
}

// TestManagerPermissionClearHistory: create with a model, a prompt whose
// bash asks, allowed; the chat
// has the prompt under the client's id, the tool and the reply. Stopped
// and started again, the history comes from the server. /clear starts a
// new OpenCode session. Stopping leaves no port listening.
func TestManagerPermissionClearHistory(t *testing.T) {
	r := newEngineRig(t, "permission")
	ctx := testutil.Context(t, 60*time.Second)
	id := r.create(t, ctx)

	const text = "[bash] Run echo hi."
	r.prompt(t, ctx, id, text, "c1")
	s := r.wait(t, id, "asking for bash", func(s koewire.Session) bool {
		return s.Activity == koewire.SessionActivityWaitingPermission && s.PendingPermission != nil
	})
	if pp := s.PendingPermission; pp.Tool != "shell" || pp.Question != nil || !pp.AllowAlways || pp.ToolUseID == nil {
		t.Errorf("pending permission %+v", pp)
	}
	// An answer by option, as Claude's, is not one OpenCode takes.
	opt := 1
	if err := r.m.AnswerPermission(ctx, id, s.PendingPermission.RequestID, provider.PermissionAnswer{Option: &opt}); err == nil {
		t.Error("an answer by option was accepted")
	}
	if err := r.m.AnswerPermission(ctx, id, s.PendingPermission.RequestID, provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	r.wait(t, id, "idle after the reply", idle)
	if ok, _ := r.posted(t, "/reply"); !ok {
		t.Error("no permission reply posted")
	}

	items := r.chat(t, ctx, id)
	u := findUser(items, text)
	if u == nil || u.ID != "c1" || u.User.Delivery != koewire.ChatUserDeliveryDelivered {
		t.Errorf("user item %+v in %+v", u, items)
	}
	if tool := findTool(items, "shell"); tool == nil || tool.State != koewire.ChatToolStateSucceeded {
		t.Errorf("bash tool %+v", tool)
	}
	if !hasAssistant(items) {
		t.Error("no assistant reply in the chat")
	}
	if !slices.ContainsFunc(items, func(it koewire.ChatItem) bool { return it.Permission != nil }) {
		t.Error("no permission item in the chat")
	}

	// The engine restarts: the session, stopped, is started again on
	// another server with the same OpenCode session, and its history
	// comes from GET /api/session/:id/message.
	agentID := *s.AgentSessionID
	r.closeAndCheckPorts(t, ctx, id)
	if err := r.m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	r.m = r.start()
	if err := r.m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	s = r.wait(t, id, "running again", func(s koewire.Session) bool {
		return s.Status == koewire.SessionStatusRunning && s.AgentSessionID != nil
	})
	if *s.AgentSessionID != agentID || s.Model == nil || *s.Model != fakeprovider.Model {
		t.Errorf("resumed agent session %v model %v, want %s %s", *s.AgentSessionID, s.Model, agentID, fakeprovider.Model)
	}
	items = r.chat(t, ctx, id)
	if findUser(items, text) == nil || findTool(items, "shell") == nil || !hasAssistant(items) {
		t.Errorf("history after resuming: %+v", items)
	}

	// /clear: a new OpenCode session on the same server; the chat says
	// the old one ended and the new one started, as with Claude.
	if err := r.m.SendPrompt(ctx, id, session.Prompt{Text: "/clear", Origin: provenance.Device("iphone-1", "iPhone")}); err != nil {
		t.Fatal(err)
	}
	s = r.wait(t, id, "on a new OpenCode session", func(s koewire.Session) bool {
		return s.AgentSessionID != nil && *s.AgentSessionID != agentID && idle(s)
	})
	items = r.chat(t, ctx, id)
	var ended, started bool
	for _, it := range items {
		if it.Status != nil && it.Status.Text != nil && *it.Status.Text == "clear" {
			ended = ended || it.Status.Code == koewire.ChatStatusCodeSessionEnded
			started = started || it.Status.Code == koewire.ChatStatusCodeSessionStarted
		}
	}
	if !ended || !started {
		t.Errorf("no clear status items in %+v", items)
	}
	if rec, _ := r.m.Store().Session(id); rec.AgentSessionID != *s.AgentSessionID {
		t.Errorf("saved agent session %q, live %q", rec.AgentSessionID, *s.AgentSessionID)
	}

	r.closeAndCheckPorts(t, ctx, id)
}

// TestManagerQuestion: the question tool arrives as an
// AskUserQuestion; the client's option goes back as the answer.
func TestManagerQuestion(t *testing.T) {
	r := newEngineRig(t, "question")
	ctx := testutil.Context(t, 30*time.Second)
	id := r.create(t, ctx)
	r.prompt(t, ctx, id, "[question] Ask me for a color.", "c1")
	s := r.wait(t, id, "asking a question", func(s koewire.Session) bool {
		return s.PendingPermission != nil && s.PendingPermission.Question != nil
	})
	q := s.PendingPermission.Question
	if len(q.Questions) != 1 {
		t.Fatalf("question %+v", q)
	}
	red := slices.IndexFunc(q.Questions[0].Options, func(o koewire.QuestionOption) bool { return o.Label == "Red" })
	if red < 0 {
		t.Fatalf("no Red option in %+v", q.Questions[0].Options)
	}
	if err := r.m.AnswerQuestion(ctx, id, s.PendingPermission.RequestID, 0, red); err != nil {
		t.Fatal(err)
	}
	r.wait(t, id, "idle after the answer", idle)
	if ok, _ := r.posted(t, "/reply"); !ok {
		t.Error("no question reply posted")
	}
	if tool := findTool(r.chat(t, ctx, id), "question"); tool == nil || tool.State != koewire.ChatToolStateSucceeded {
		t.Errorf("question tool %+v", tool)
	}
	r.closeAndCheckPorts(t, ctx, id)
}

// TestManagerCancel: interrupting posts interrupt and the session goes
// back to idle.
func TestManagerCancel(t *testing.T) {
	r := newEngineRig(t, "abort")
	ctx := testutil.Context(t, 30*time.Second)
	id := r.create(t, ctx)
	r.prompt(t, ctx, id, "[slow] Write a long story.", "c1")
	r.wait(t, id, "working", func(s koewire.Session) bool { return s.Activity == koewire.SessionActivityWorking })
	if err := r.m.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.posted(t, "/interrupt"); !ok {
		t.Error("no interrupt posted")
	}
	r.wait(t, id, "idle after the interruption", idle)
	// The abort's own events leave it idle too.
	time.Sleep(200 * time.Millisecond)
	if s, _ := r.m.Session(id); !idle(s) {
		t.Errorf("session after abort %+v", s)
	}
	r.closeAndCheckPorts(t, ctx, id)
}

// askedIn is the permission.asked events of a recording, in order: their
// request id, tool call and command.
type askedRequest struct {
	ID, CallID, Command string
}

func askedIn(t *testing.T, name string) []askedRequest {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	var out []askedRequest
	for _, ev := range rec.Events() {
		if ev.Type != "permission.asked" {
			continue
		}
		var p struct {
			ID        string   `json:"id"`
			Resources []string `json:"resources"`
			Source    struct {
				ID string `json:"id"`
			} `json:"source"`
		}
		if err := json.Unmarshal(ev.Data, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, askedRequest{ID: p.ID, CallID: p.Source.ID, Command: strings.Join(p.Resources, " ")})
	}
	return out
}

// TestManagerParallelPermissions: two shell calls of one message ask two
// permissions at once. The session shows the first; allowing it replies to
// that request (not the other), then the second is shown with its own
// command and can be answered, and the turn finishes.
func TestManagerParallelPermissions(t *testing.T) {
	asked := askedIn(t, "permission_parallel")
	if len(asked) != 2 {
		t.Fatalf("the recording asks %d permissions, want 2", len(asked))
	}
	r := newEngineRig(t, "permission_parallel")
	ctx := testutil.Context(t, 60*time.Second)
	id := r.create(t, ctx)
	r.prompt(t, ctx, id, "[bash2] Run two commands.", "c1")

	replies := func() []string {
		var out []string
		for _, req := range script.ReadLog(t, r.log) {
			if req.Method == http.MethodPost && strings.Contains(req.Path, "/permission/") {
				out = append(out, req.Path)
			}
		}
		return out
	}
	for i, a := range asked {
		s := r.wait(t, id, "asking for "+a.Command, func(s koewire.Session) bool {
			return s.PendingPermission != nil && s.PendingPermission.Message.Text == a.Command
		})
		if pp := s.PendingPermission; pp.Tool != "shell" || !pp.AllowAlways || pp.Question != nil || pp.ToolUseID == nil {
			t.Errorf("pending permission %d: %+v", i, pp)
		}
		if err := r.m.AnswerPermission(ctx, id, s.PendingPermission.RequestID, provider.PermissionAnswer{Granted: true}); err != nil {
			t.Fatal(err)
		}
		if got := replies(); len(got) != i+1 || !strings.HasSuffix(got[i], "/permission/"+a.ID+"/reply") {
			t.Fatalf("replies after answering %q: %q, want …/permission/%s/reply", a.Command, got, a.ID)
		}
	}
	r.wait(t, id, "idle after both replies", idle)
	items := r.chat(t, ctx, id)
	var tools, perms int
	for _, it := range items {
		if it.Tool != nil && it.Tool.Name == "shell" && it.Tool.State == koewire.ChatToolStateSucceeded {
			tools++
		}
		if it.Permission != nil {
			perms++
			if it.Permission.Outcome == nil || *it.Permission.Outcome != koewire.ChatPermissionOutcomeAllowed {
				t.Errorf("permission item %+v", it.Permission)
			}
		}
	}
	if tools != 2 || perms != 2 {
		t.Errorf("%d shell tools succeeded and %d permission items, want 2 and 2: %+v", tools, perms, items)
	}
	r.closeAndCheckPorts(t, ctx, id)
}

// TestManagerHistoryOfStoppedSession: reading the history of a
// stopped session never creates an OpenCode session (one that was never
// started, or whose saved session the server no longer has: an empty
// history), and parallel reads of one session run one server at a time.
func TestManagerHistoryOfStoppedSession(t *testing.T) {
	r := newEngineRig(t, "", script.EnvSlowMessages+"=300ms")
	ctx := testutil.Context(t, 60*time.Second)
	creates := func() int {
		n := 0
		for _, req := range script.ReadLog(t, r.log) {
			if req.Method == http.MethodPost && req.Path == "/api/session" {
				n++
			}
		}
		return n
	}

	// Never started.
	rec, err := r.m.Create(ctx, session.CreateRequest{Name: "OC", Cwd: r.cwd, Provider: koewire.AgentProviderOpencode, Model: fakeprovider.Model, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if items := r.chat(t, ctx, rec.ID()); len(items) != 0 {
		t.Errorf("history of a session never started: %+v", items)
	}
	if n := creates(); n != 0 {
		t.Errorf("reading the history created %d OpenCode sessions", n)
	}

	// Parallel reads: each server's requests end before the next one's
	// begin.
	id := r.create(t, ctx)
	r.closeAndCheckPorts(t, ctx, id)
	errs := make(chan error, 4)
	for range 4 {
		go func() {
			_, err := r.m.ChatHistory(ctx, id, "", "", 50)
			errs <- err
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	type span struct{ first, last int64 }
	spans := map[string]*span{}
	var hosts []string
	for _, req := range script.ReadLog(t, r.log) {
		if req.Time < 0 || req.Host == "" {
			continue
		}
		sp := spans[req.Host]
		if sp == nil {
			sp = &span{first: req.Time}
			spans[req.Host] = sp
			hosts = append(hosts, req.Host)
		}
		sp.last = req.Time
	}
	for i := 1; i < len(hosts); i++ {
		if prev, cur := spans[hosts[i-1]], spans[hosts[i]]; cur.first < prev.last {
			t.Errorf("servers %s and %s ran at the same time", hosts[i-1], hosts[i])
		}
	}

	// Started once, then its OpenCode session is gone from the server's
	// store.
	if err := os.Remove(filepath.Join(r.dataDir, "fakeopencode", "sessions.json")); err != nil {
		t.Fatal(err)
	}
	before := creates()
	for _, it := range r.chat(t, ctx, id) {
		if it.User != nil || it.Assistant != nil || it.Tool != nil {
			t.Errorf("history of a session the server lost: %+v", it)
		}
	}
	if n := creates() - before; n != 0 {
		t.Errorf("reading the history created %d OpenCode sessions", n)
	}
}

// TestManagerStopIsNoServerFailure: stopping a session ends its server
// because the engine asked; the chat gets the session's end, not «the
// OpenCode server ended» as when it dies by itself.
func TestManagerStopIsNoServerFailure(t *testing.T) {
	r := newEngineRig(t, "")
	ctx := testutil.Context(t, 30*time.Second)
	id := r.create(t, ctx)
	sub := r.m.Subscribe(session.SubscribeOptions{SessionID: id})
	defer sub.Close()
	if err := r.m.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	r.wait(t, id, "stopped", func(s koewire.Session) bool { return s.Status == koewire.SessionStatusStopped })
	var ended bool
	for sub.Pending() > 0 {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		up, ok := ev.Frame.(*koewire.ChatUpsert)
		if !ok {
			continue
		}
		if up.Item.Error != nil {
			t.Errorf("stopping added the error %q", up.Item.Error.Message)
		}
		ended = ended || up.Item.Status != nil && up.Item.Status.Code == koewire.ChatStatusCodeSessionEnded
	}
	if !ended {
		t.Error("no session_ended item")
	}
}
