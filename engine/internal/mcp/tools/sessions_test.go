// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// liveSessions are sessions that change: the engine's sessions and the
// lifecycle the tools drive, guarded for the tools' waits.
type liveSessions struct {
	mu       sync.Mutex
	sessions []koewire.Session
	// waits are the dates the sessions that wait began waiting
	// (SessionWaits).
	waits    map[string]time.Time
	projects []koewire.Project
	// onStart runs (unlocked) after a session starts: the test moves it on.
	onStart func(id string)
	// startErr, when set, is what a start returns (Resume, NewProject's).
	startErr error
	started  []string
	closed   []string
	deleted  []string
	prompts  []string // "id: text"
	// origins are the prompts' provenance, in their order.
	origins []provenance.Origin
	created []session.CreateRequest
	// clears are the clears asked (RequestClear): "id: handoff".
	clears []string
	// typing holds every session's input gate (a user typing).
	typing bool
	// inputs watch the input gate (WatchInput); turns the turns' ends.
	inputs []func(string)
	turns  []func(session.TurnEnded)
}

// CanTakeInput is the sessions' gate, read from their snapshots.
func (l *liveSessions) CanTakeInput(id string) session.InputHolds {
	s, ok := l.Session(id)
	l.mu.Lock()
	typing := l.typing
	l.mu.Unlock()
	var h session.InputHolds
	switch {
	case !ok || s.Status == koewire.SessionStatusStopped:
		return session.HoldNotRunning
	case s.Status == koewire.SessionStatusStarting:
		h |= session.HoldStarting
	}
	switch s.Activity {
	case koewire.SessionActivityWaitingFolderTrust:
		h |= session.HoldStartupDialog
	case koewire.SessionActivityWaitingDialog:
		h |= session.HoldAgentDialog
	case koewire.SessionActivityWorking:
		h |= session.HoldTurn
	case koewire.SessionActivityWaitingPermission:
		h |= session.HoldAwaiting
	}
	if typing {
		h |= session.HoldTyping
	}
	return h
}

func (l *liveSessions) WatchInput(fn func(string)) func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.inputs = append(l.inputs, fn)
	return func() {}
}

func (l *liveSessions) WatchTurns(fn func(session.TurnEnded)) func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.turns = append(l.turns, fn)
	return func() {}
}

// WaitInput is session.Manager.WaitInput on the rig's gate.
func (l *liveSessions) WaitInput(ctx context.Context, id string, done func(session.InputHolds) bool) (session.InputHolds, error) {
	changed := make(chan struct{}, 1)
	l.WatchInput(func(string) {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	for {
		h := l.CanTakeInput(id)
		if done(h) {
			return h, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return h, ctx.Err()
		}
	}
}

// changed raises the gate's change signal for id.
func (l *liveSessions) changed(id string) {
	l.mu.Lock()
	fns := slices.Clone(l.inputs)
	l.mu.Unlock()
	for _, fn := range fns {
		fn(id)
	}
}

// setTyping holds or frees every session's gate.
func (l *liveSessions) setTyping(id string, typing bool) {
	l.mu.Lock()
	l.typing = typing
	l.mu.Unlock()
	l.changed(id)
}

// deliver is the delivery entry of the rig's queue: it records the prompt
// (the user's own with no provenance).
func (l *liveSessions) deliver(ctx context.Context, id string, d session.Delivery) (session.NotNow, error) {
	if h := l.CanTakeInput(id); !h.OK() {
		return session.NotNowBusy, nil
	}
	if err := l.SendPrompt(ctx, id, session.Prompt{Text: d.Text, Origin: d.Origin}); err != nil {
		return "", err
	}
	// The agent takes it and its turn ends at once.
	l.mu.Lock()
	fns := slices.Clone(l.turns)
	l.mu.Unlock()
	for _, fn := range fns {
		fn(session.TurnEnded{SessionID: id, MessageIDs: []string{d.ID}, Outcome: session.OutcomeFinished})
	}
	return "", nil
}

func (l *liveSessions) Session(id string) (koewire.Session, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.sessions {
		if strings.EqualFold(s.ID, id) {
			return s, true
		}
	}
	return koewire.Session{}, false
}

func (l *liveSessions) Sessions() []koewire.Session {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]koewire.Session(nil), l.sessions...)
}

// IsOpen: a stopped session of the fake is closed, never reopened by the
// engine.
func (l *liveSessions) IsOpen(string) bool { return false }

func (l *liveSessions) SessionWaits() ([]koewire.Session, map[string]time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]koewire.Session(nil), l.sessions...), maps.Clone(l.waits)
}

func (l *liveSessions) Project(id string) (koewire.Project, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range l.projects {
		if strings.EqualFold(p.ID, id) {
			return p, true
		}
	}
	return koewire.Project{}, false
}

func (l *liveSessions) Projects() []koewire.Project {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]koewire.Project(nil), l.projects...)
}

func (l *liveSessions) update(id string, fn func(*koewire.Session)) {
	l.mu.Lock()
	for i := range l.sessions {
		if l.sessions[i].ID == id {
			fn(&l.sessions[i])
		}
	}
	l.mu.Unlock()
	l.changed(id)
}

func (l *liveSessions) Resume(_ context.Context, id string) error {
	l.mu.Lock()
	startErr := l.startErr
	l.mu.Unlock()
	if startErr != nil {
		return startErr
	}
	l.update(id, func(s *koewire.Session) { s.Status = koewire.SessionStatusStarting })
	l.mu.Lock()
	l.started = append(l.started, id)
	fn := l.onStart
	l.mu.Unlock()
	if fn != nil {
		fn(id)
	}
	return nil
}

func (l *liveSessions) Close(_ context.Context, id string) error {
	l.update(id, func(s *koewire.Session) {
		s.Status, s.Activity = koewire.SessionStatusStopped, koewire.SessionActivityIdle
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = append(l.closed, id)
	return nil
}

func (l *liveSessions) Delete(_ context.Context, id string) error {
	l.mu.Lock()
	l.deleted = append(l.deleted, id)
	for i, s := range l.sessions {
		if s.ID == id {
			l.sessions = append(l.sessions[:i], l.sessions[i+1:]...)
			break
		}
	}
	l.mu.Unlock()
	l.changed(id)
	return nil
}

func (l *liveSessions) SendPrompt(_ context.Context, id string, p session.Prompt) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prompts = append(l.prompts, id+": "+p.Text)
	l.origins = append(l.origins, p.Origin)
	return nil
}

// RequestClear keeps the clear asked; it runs now when the session is
// not in a turn.
func (l *liveSessions) RequestClear(_ context.Context, id, handoff string) (bool, error) {
	s, _ := l.Session(id)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clears = append(l.clears, id+": "+handoff)
	return s.Activity == koewire.SessionActivityIdle, nil
}

func (l *liveSessions) cleared() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.clears...)
}

func (l *liveSessions) Create(_ context.Context, req session.CreateRequest) (session.Record, error) {
	l.mu.Lock()
	s := koewire.Session{ID: "0b000000-0000-4000-8000-0000000000ff", Name: req.Name, Kind: koewire.SessionKindAgent,
		FullPath: req.Cwd, Status: koewire.SessionStatusStarting, Activity: koewire.SessionActivityIdle}
	if s.Name == "" {
		s.Name = filepath.Base(req.Cwd)
	}
	if req.ProjectID != "" {
		s.ProjectID = &req.ProjectID
	}
	l.sessions = append(l.sessions, s)
	l.created = append(l.created, req)
	fn := l.onStart
	l.mu.Unlock()
	l.changed(s.ID)
	if fn != nil {
		fn(s.ID)
	}
	return session.Record{Session: s}, nil
}

// NewProject makes the project and its main session, as
// session.Manager.NewProject: named after the project unless req.Main
// names it, at the root, started when req.Start.
func (l *liveSessions) NewProject(ctx context.Context, req session.NewProjectRequest) (koewire.Project, session.Record, error) {
	l.mu.Lock()
	p := koewire.Project{ID: "0a000000-0000-4000-8000-0000000000ff", Name: req.Name, RootDirectory: &req.Root, MainSessionID: new(newMainSession)}
	l.projects = append(l.projects, p)
	main := req.Main
	if main.Name == "" {
		main.Name = req.Name
	}
	main.Cwd, main.ProjectID, main.NoStart = req.Root, p.ID, !req.Start
	s := koewire.Session{ID: newMainSession, Name: main.Name, Kind: koewire.SessionKindAgent, FullPath: req.Root,
		ProjectID: &p.ID, Status: koewire.SessionStatusStopped, Activity: koewire.SessionActivityIdle}
	l.sessions = append(l.sessions, s)
	l.created = append(l.created, main)
	l.mu.Unlock()
	if req.MakeRoot {
		if err := os.MkdirAll(req.Root, 0o755); err != nil {
			return koewire.Project{}, session.Record{}, err
		}
	}
	if req.Start {
		if err := l.Resume(ctx, newMainSession); err != nil {
			return p, session.Record{Session: s}, err
		}
	}
	return p, session.Record{Session: s}, nil
}

// NewSessionAgent is the project's agent, else Claude Code: every agent a
// test gives a project can run.
func (l *liveSessions) NewSessionAgent(_ context.Context, projectID string) (string, error) {
	if p, ok := l.Project(projectID); ok && p.Agent != nil {
		return *p.Agent, nil
	}
	return "claude_code", nil
}

// newMainSession is the id of the main session NewProject makes.
const newMainSession = "0c000000-0000-4000-8000-0000000000ff"

func (l *liveSessions) snapshot() (started, closed, deleted, prompts []string, created []session.CreateRequest) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.started...), append([]string(nil), l.closed...), append([]string(nil), l.deleted...),
		append([]string(nil), l.prompts...), append([]session.CreateRequest(nil), l.created...)
}

// becomeReady makes a started session ready after a moment.
func (l *liveSessions) becomeReady(id string) {
	go func() {
		time.Sleep(50 * time.Millisecond)
		l.update(id, func(s *koewire.Session) {
			s.Status, s.Activity = koewire.SessionStatusRunning, koewire.SessionActivityIdle
		})
	}()
}

const (
	sessCaller  = "0b000000-0000-4000-8000-000000000001"
	sessMain    = "0b000000-0000-4000-8000-000000000002"
	sessPerm    = "0b000000-0000-4000-8000-000000000003"
	sessReplied = "0b000000-0000-4000-8000-000000000004"
	sessStopped = "0b000000-0000-4000-8000-000000000005"
	sessBusy    = "0b000000-0000-4000-8000-000000000006"
	projApp     = "0a000000-0000-4000-8000-000000000001"
)

func newSessionTools(t *testing.T) (*Tools, *liveSessions, string) {
	t.Helper()
	root := t.TempDir()
	main := sessMain
	running := func(id, name string) koewire.Session {
		pid := projApp
		return koewire.Session{ID: id, Name: name, Kind: koewire.SessionKindAgent, ProjectID: &pid, FullPath: filepath.Join(root, name),
			Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle, ActiveSubagentIDs: []string{}}
	}
	replied := int64(1_700_000_000_000)
	perm := running(sessPerm, "perm")
	perm.Activity = koewire.SessionActivityWaitingPermission
	perm.PendingPermission = &koewire.PendingPermission{Tool: "Bash", Message: texts.PermissionMessage("Run ls")}
	rep := running(sessReplied, "replied")
	rep.AwaitingReplySince = &replied
	stopped := running(sessStopped, "stopped")
	stopped.Status = koewire.SessionStatusStopped
	stopped.AwaitingReplySince = &replied // a closed session waits for nobody
	busy := running(sessBusy, "busy")
	busy.Activity = koewire.SessionActivityWorking
	mainS := running(sessMain, "App")
	mainS.Status = koewire.SessionStatusStopped
	live := &liveSessions{
		sessions: []koewire.Session{running(sessCaller, "caller"), mainS, perm, rep, stopped, busy},
		waits:    map[string]time.Time{sessPerm: time.UnixMilli(replied).Add(time.Hour)},
		projects: []koewire.Project{{ID: projApp, Name: "App", RootDirectory: &root, MainSessionID: &main}},
	}
	svc, err := messages.New(messages.Config{Sessions: live, Input: live, Deliver: live.deliver})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start()
	t.Cleanup(svc.Close)
	tl := New(Deps{Sessions: live, Lifecycle: live, Input: live, Messages: svc})
	t.Cleanup(tl.Close)
	return tl, live, root
}

func run(tl *Tools, tool string, args Args) *koewire.McpCallResult {
	return tl.Run(Call{Ctx: context.Background(), Session: sessCaller}, tool, args)
}

func TestListSessions(t *testing.T) {
	tl, _, root := newSessionTools(t)
	res := run(tl, "list_sessions", Args{})
	if isError(res) {
		t.Fatalf("list_sessions failed: %s", text(res))
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(text(res)), &list); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text(res))
	}
	byName := map[string]map[string]any{}
	for _, d := range list {
		byName[d["name"].(string)] = d
		for _, gone := range []string{"is_active", "is_orchestrator"} {
			if _, ok := d[gone]; ok {
				t.Errorf("%s has %s", d["name"], gone)
			}
		}
	}
	if len(list) != 6 {
		t.Fatalf("got %d sessions, want 6", len(list))
	}
	caller := byName["caller"]
	if caller["id"] != sessCaller || caller["type"] != "agent" || caller["path"] != filepath.Join(root, "caller") ||
		caller["is_running"] != true || caller["project"] != "App" || caller["needs_attention"] != nil {
		t.Errorf("caller = %v", caller)
	}
	if byName["App"]["is_main"] != true || byName["App"]["is_running"] != false {
		t.Errorf("main = %v", byName["App"])
	}
	// The reply waits since its own date, before the permission that began
	// an hour later.
	rep := byName["replied"]
	if rep["needs_attention"] != true || rep["attention_reason"] != "turn_ended" || rep["attention_rank"] != float64(1) ||
		rep["waiting_since"] != "2023-11-14T22:13:20Z" || rep["is_next_needing_attention"] != true {
		t.Errorf("replied = %v", rep)
	}
	perm := byName["perm"]
	if perm["attention_reason"] != "permission" || perm["attention_rank"] != float64(2) || perm["is_next_needing_attention"] != nil || perm["waiting_since"] != "2023-11-14T23:13:20Z" {
		t.Errorf("perm = %v", perm)
	}
	if byName["stopped"]["needs_attention"] != nil || byName["busy"]["needs_attention"] != nil {
		t.Errorf("stopped/busy need attention: %v %v", byName["stopped"], byName["busy"])
	}
	empty := New(Deps{Sessions: &liveSessions{}, Lifecycle: &liveSessions{}})
	if got := text(run(empty, "list_sessions", Args{})); got != "No sessions found." {
		t.Errorf("empty = %q", got)
	}
}

func TestAttentionReasons(t *testing.T) {
	since := int64(5)
	q := koewire.Session{Status: koewire.SessionStatusRunning, PendingPermission: &koewire.PendingPermission{Question: &koewire.Question{}}}
	exited := koewire.Session{Status: koewire.SessionStatusStopped, State: new(koewire.SessionStateWaitingForUser),
		WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalEngine, Reason: new(koewire.SessionBlockReasonAgentExited)}}
	cases := map[string]koewire.Session{
		"question":   q,
		"blocked":    {Status: koewire.SessionStatusStarting, Activity: koewire.SessionActivityWaitingFolderTrust},
		"permission": {Status: koewire.SessionStatusRunning, HoldingPeerMessage: true},
		"turn_ended": {Status: koewire.SessionStatusRunning, AwaitingReplySince: &since},
		"":           {Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityWorking, AwaitingReplySince: &since},
	}
	for want, s := range cases {
		if got := attentionReason(s); got != want {
			t.Errorf("attentionReason(%+v) = %q, want %q", s, got, want)
		}
	}
	// A block the engine keeps on a stopped session needs the user, with
	// its reason; a stopped session whose turn ended does not.
	if got := attentionReason(exited); got != "blocked" {
		t.Errorf("agent exited = %q", got)
	}
	if got := attentionReason(koewire.Session{Status: koewire.SessionStatusStopped, AwaitingReplySince: &since}); got != "" {
		t.Errorf("stopped, turn ended = %q", got)
	}
}

func TestAddAttention(t *testing.T) {
	retry := int64(1_700_000_000_000)
	limit := koewire.Session{Status: koewire.SessionStatusRunning, State: new(koewire.SessionStateWaitingForUser),
		WaitingFor: &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalProtocol,
			Reason: new(koewire.SessionBlockReasonUsageLimit), RetryAt: &retry}}
	d := map[string]any{}
	addAttention(d, session.AttentionOf(limit))
	want := map[string]any{"attention_reason": "blocked", "block_reason": "usage_limit", "retry_at": "2023-11-14T22:13:20Z"}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("usage limit = %v, want %v", d, want)
	}
	// A block with no reason known for certain has none.
	limit.WaitingFor = &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Signal: koewire.WaitSignalEngine}
	d = map[string]any{}
	addAttention(d, session.AttentionOf(limit))
	if !reflect.DeepEqual(d, map[string]any{"attention_reason": "blocked"}) {
		t.Errorf("no reason = %v", d)
	}
}

func TestOpenSession(t *testing.T) {
	tl, live, _ := newSessionTools(t)
	live.onStart = live.becomeReady

	res := run(tl, "open_session", Args{"session": "stopped", "open": false})
	if isError(res) || text(res) != "Session stopped started in the background and is ready; the user's screen did not change. You can send_message it." {
		t.Fatalf("open false = %q", text(res))
	}
	if started, _, _, _, _ := live.snapshot(); len(started) != 1 || started[0] != sessStopped {
		t.Errorf("started = %v", started)
	}
	if s, _ := live.Session(sessStopped); s.Status != koewire.SessionStatusRunning {
		t.Errorf("not ready when the call returned: %+v", s)
	}
	res = run(tl, "open_session", Args{"session": "repl", "open": false})
	if text(res) != "Session replied is running and ready; the user's screen did not change. You can send_message it." {
		t.Errorf("running, partial = %q", text(res))
	}
	live.update(sessStopped, func(s *koewire.Session) { s.Dormant = new(true) })
	res = run(tl, "open_session", Args{"session": "stopped", "open": false})
	if started, _, _, _, _ := live.snapshot(); isError(res) || len(started) != 1 {
		t.Fatalf("background open started an available session: %v", started)
	}
	// A project's name opens its main session.
	res = run(tl, "open_session", Args{"session": "app"})
	// No app where the user is could show it: the call says the screen did not move.
	if isError(res) || text(res) != "Session App is running, but the user's screen did not change: no app where the user is could show it.\ndevice_switched: false" {
		t.Errorf("open main = %q", text(res))
	}
	res = run(tl, "open_session", Args{"session": "nope"})
	if !isError(res) || text(res) != "Failed to switch session: session not found: nope" {
		t.Errorf("unknown = %q", text(res))
	}
	res = run(tl, "open_session", Args{"session": "nope", "open": false})
	if text(res) != "Failed to start session: session not found: nope" {
		t.Errorf("unknown, open false = %q", text(res))
	}
	if res := run(tl, "open_session", Args{"session": ""}); text(res) != "Missing required parameter: session" {
		t.Errorf("empty = %q", text(res))
	}
}

func TestOpenSessionNotReady(t *testing.T) {
	tl, live, _ := newSessionTools(t)
	old := ReadyTimeout
	ReadyTimeout = 200 * time.Millisecond
	defer func() { ReadyTimeout = old }()
	res := run(tl, "open_session", Args{"session": "stopped", "open": false})
	// Nothing structured explains the wait: it says so, and guesses
	// nothing.
	if !isError(res) || !strings.Contains(text(res), "Failed to start session: session 'stopped' did not become ready in 0 s: its state is starting, and nothing its agent reports explains why it does not take input.") ||
		strings.Contains(text(res), "probably") {
		t.Errorf("timeout = %q", text(res))
	}
	// A wait the classifier knows is named, with where it comes from.
	live.onStart = func(id string) {
		live.update(id, func(s *koewire.Session) {
			s.Status, s.Activity = koewire.SessionStatusRunning, koewire.SessionActivityWaitingPermission
			s.State = new(koewire.SessionStateWaitingForUser)
			s.WaitingFor = &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission, Signal: koewire.WaitSignalProtocol}
		})
	}
	live.update(sessStopped, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	res = run(tl, "open_session", Args{"session": "stopped", "open": false})
	if !isError(res) || !strings.Contains(text(res), "did not become ready in 0 s: it is waiting_for_user, waiting for the user's permission for a tool or a message (reported by the agent's protocol).") {
		t.Errorf("permission = %q", text(res))
	}
	live.onStart = func(id string) {
		live.update(id, func(s *koewire.Session) {
			s.State, s.WaitingFor = nil, nil
			s.Activity = koewire.SessionActivityWaitingFolderTrust
		})
	}
	live.update(sessStopped, func(s *koewire.Session) { s.Status = koewire.SessionStatusStopped })
	res = run(tl, "open_session", Args{"session": "stopped", "open": false})
	if !isError(res) || !strings.Contains(text(res), "session 'stopped' is waiting for the user to trust its folder in its terminal") {
		t.Errorf("folder trust = %q", text(res))
	}
}

func TestCreateSession(t *testing.T) {
	tl, live, root := newSessionTools(t)
	live.onStart = live.becomeReady

	dir := filepath.Join(root, "new", "deep")
	res := run(tl, "create_session", Args{"path": dir, "prompt": "  start on the task  "})
	if isError(res) {
		t.Fatalf("create = %q", text(res))
	}
	want := "Session created and launched: deep\nPath: " + dir + "\nID: 0b000000-0000-4000-8000-0000000000ff\nProject: App\n" +
		"The folder did not exist and was created.\ndevice_switched: false\nFirst message delivered; the session is working on it."
	if text(res) != want {
		t.Errorf("create =\n%s\nwant\n%s", text(res), want)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Errorf("folder not created: %v", err)
	}
	_, _, _, prompts, created := live.snapshot()
	if len(created) != 1 || created[0].Cwd != dir || created[0].ProjectID != projApp {
		t.Errorf("created = %+v", created)
	}
	if len(prompts) != 1 || prompts[0] != "0b000000-0000-4000-8000-0000000000ff: start on the task" {
		t.Errorf("prompts = %v", prompts)
	}
	// A session's first message is that session's, never the user's word.
	live.mu.Lock()
	origin := live.origins[0]
	live.mu.Unlock()
	if origin.Kind != provenance.KindSession || origin.SenderID != sessCaller || origin.SenderName != "caller" {
		t.Errorf("first message's origin = %+v", origin)
	}
	// From no session (the user's terminal) it is the user's own prompt.
	tl.Run(Call{Ctx: context.Background()}, "create_session", Args{"path": filepath.Join(root, "mine"), "prompt": "go"})
	live.mu.Lock()
	origin = live.origins[len(live.origins)-1]
	live.mu.Unlock()
	if origin.Kind != "" {
		t.Errorf("the user's first message's origin = %+v", origin)
	}

	// Relative to a project's root; another session on the folder; a new
	// project for an unknown name.
	res = run(tl, "create_session", Args{"path": "caller", "project": "App", "name": "second"})
	if !strings.Contains(text(res), "Path: "+filepath.Join(root, "caller")) || !strings.Contains(text(res), "Note: another session ('caller') already uses this folder.") {
		t.Errorf("relative = %q", text(res))
	}
	other := t.TempDir()
	res = run(tl, "create_session", Args{"path": other, "project": "Zeta"})
	if !strings.Contains(text(res), "Project: Zeta") {
		t.Errorf("new project = %q", text(res))
	}
	if p, ok := tl.findProjectStrict("zeta"); !ok || *p.RootDirectory != other {
		t.Errorf("project not created: %+v", p)
	}

	if res := run(tl, "create_session", Args{"path": "rel/dir"}); text(res) != "Failed to create session: path must be absolute (or start with ~), or relative to the root folder of an existing project passed in `project`: rel/dir" {
		t.Errorf("relative without project = %q", text(res))
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := run(tl, "create_session", Args{"path": file}); text(res) != "Failed to create session: path is a file, not a directory: "+file {
		t.Errorf("file = %q", text(res))
	}
	if res := run(tl, "create_session", Args{"path": ""}); text(res) != "Missing required parameter: path" {
		t.Errorf("empty = %q", text(res))
	}
}

// A session create_session saved whose agent did not start stays, and the
// failure says so with its id: trying again opens it (open_session), and
// creates neither another project nor another session.
func TestCreateSessionInNewProjectNotStarted(t *testing.T) {
	tl, live, _ := newSessionTools(t)
	live.startErr = errors.New("claude: command not found")
	dir := filepath.Join(t.TempDir(), "zeta")
	res := run(tl, "create_session", Args{"path": dir, "project": "Zeta", "name": "Delegate"})
	want := "Failed to create session: session 'Delegate' (" + newMainSession + ") was created as the main session of the new project 'Zeta', " +
		"but its agent did not start: claude: command not found. It stays: open_session it once that is fixed, instead of creating another."
	if text(res) != want {
		t.Fatalf("create =\n%s\nwant\n%s", text(res), want)
	}
	_, _, _, _, created := live.snapshot()
	if len(created) != 1 || created[0].Name != "Delegate" || created[0].NoStart {
		t.Fatalf("created = %+v", created)
	}

	// Once the agent can start, the retry the failure names opens it.
	live.mu.Lock()
	live.startErr = nil
	live.mu.Unlock()
	live.onStart = live.becomeReady
	if res := run(tl, "open_session", Args{"session": newMainSession, "open": false}); isError(res) {
		t.Fatalf("open_session = %q", text(res))
	}
	started, _, _, _, created := live.snapshot()
	if len(started) != 1 || started[0] != newMainSession || len(created) != 1 {
		t.Errorf("started %v, created %+v", started, created)
	}
	if n := len(live.Projects()); n != 2 {
		t.Errorf("%d projects, want App and Zeta", n)
	}
}

func TestCreateSessionPromptNotDelivered(t *testing.T) {
	tl, live, root := newSessionTools(t)
	old := ReadyTimeout
	ReadyTimeout = 200 * time.Millisecond
	defer func() { ReadyTimeout = old }()
	res := run(tl, "create_session", Args{"path": filepath.Join(root, "slow"), "prompt": "go"})
	if isError(res) || !strings.Contains(text(res), "First message not sent: session 'slow' did not become ready in 0 s") {
		t.Errorf("not ready = %q", text(res))
	}
	if _, _, _, prompts, _ := live.snapshot(); len(prompts) != 0 {
		t.Errorf("prompts = %v", prompts)
	}
}

func TestDeleteSession(t *testing.T) {
	tl, live, _ := newSessionTools(t)
	cases := []struct{ query, want string }{
		{"caller", "Failed to delete session: cannot delete the session this agent is running in — do it from another session or ask the user"},
		{strings.ToUpper(sessCaller), "Failed to delete session: cannot delete the session this agent is running in — do it from another session or ask the user"},
		{"app", "Failed to delete session: 'App' is the main session of project 'App': it goes with the project (delete_project), it cannot be deleted alone"},
		{"rep", "Failed to delete session: no exact match for 'rep'; deletion requires the exact name or UUID. Candidates: 'replied' (" + sessReplied + ")"},
		{"nope", "Failed to delete session: session not found: nope"},
		{"", "Missing required parameter: session"},
	}
	for _, c := range cases {
		res := run(tl, "delete_session", Args{"session": c.query})
		if !isError(res) || text(res) != c.want {
			t.Errorf("delete %q = %q, want %q", c.query, text(res), c.want)
		}
	}
	res := run(tl, "delete_session", Args{"session": "REPLIED"})
	if isError(res) || text(res) != "Session deleted: replied. The project folder was not modified." {
		t.Errorf("delete = %q", text(res))
	}
	if _, _, deleted, _, _ := live.snapshot(); len(deleted) != 1 || deleted[0] != sessReplied {
		t.Errorf("deleted = %v", deleted)
	}
}

func TestStopSession(t *testing.T) {
	tl, live, _ := newSessionTools(t)
	cases := []struct{ query, want string }{
		{"caller", "Failed to stop session: cannot stop the session this agent is running in — do it from another session or ask the user"},
		{"bus", "Failed to stop session: session not found: bus (use UUID or exact name from list_sessions)"},
		{"busy", "Failed to stop session: 'busy' is working on a turn; stopping it now would cut that off. Wait until it is idle (get_sessions_overview), or tell the user and pass force: true only if they confirm."},
		{"perm", "Failed to stop session: 'perm' is waiting for the user to grant a permission; stopping it now would cut that off. Wait until it is idle (get_sessions_overview), or tell the user and pass force: true only if they confirm."},
	}
	for _, c := range cases {
		res := run(tl, "stop_session", Args{"session": c.query})
		if !isError(res) || text(res) != c.want {
			t.Errorf("stop %q = %q, want %q", c.query, text(res), c.want)
		}
	}
	if res := run(tl, "stop_session", Args{"session": "stopped"}); isError(res) || text(res) != "Session stopped was already stopped." {
		t.Errorf("stopped = %q", text(res))
	}
	if res := run(tl, "stop_session", Args{"session": "busy", "force": true}); isError(res) || text(res) != "Session stopped: busy. It stays saved with its conversation; open_session resumes it." {
		t.Errorf("force = %q", text(res))
	}
	if res := run(tl, "stop_session", Args{"session": "replied"}); isError(res) {
		t.Errorf("idle = %q", text(res))
	}
	if _, closed, _, _, _ := live.snapshot(); len(closed) != 2 || closed[0] != sessBusy || closed[1] != sessReplied {
		t.Errorf("closed = %v", closed)
	}
}

func TestBusyReason(t *testing.T) {
	cases := map[string]koewire.Session{
		"waiting for the user to answer a question": {PendingPermission: &koewire.PendingPermission{Question: &koewire.Question{}}},
		"compacting its context":                    {Activity: koewire.SessionActivityCompacting},
		"running subagents":                         {ActiveSubagentIDs: []string{"a"}},
		"":                                          {Activity: koewire.SessionActivityIdle},
	}
	for want, s := range cases {
		if got := session.BusyReason(s); got != want {
			t.Errorf("BusyReason = %q, want %q", got, want)
		}
	}
}

// clear_session keeps the clear in the session's record through the
// engine (RequestClear), never as a typed prompt: «cleared» when it ran at
// once, «queued» while the caller's turn runs; the handoff goes with its
// prefix as the app's message.
func TestClearSession(t *testing.T) {
	tl, live, _ := newSessionTools(t)
	res := run(tl, "clear_session", Args{})
	if isError(res) || text(res) != "Session cleared. Conversation history has been reset." {
		t.Fatalf("clear = %q", text(res))
	}

	live.update(sessCaller, func(s *koewire.Session) { s.Activity = koewire.SessionActivityWorking })
	res = run(tl, "clear_session", Args{"handoff": "  go on with X  "})
	if isError(res) || text(res) != "Clear queued: it runs when your turn ends, and your handoff will be the first message of the fresh conversation. End your turn now with a one-line note to the user." {
		t.Fatalf("handoff = %q", text(res))
	}
	res = run(tl, "clear_session", Args{})
	if isError(res) || !strings.HasPrefix(text(res), "Clear queued: it runs when your turn ends.") {
		t.Fatalf("mid-turn = %q", text(res))
	}
	want := []string{sessCaller + ": ", sessCaller + ": " + provenance.AppMessagePrefix + HandoffPrefix + "\n\ngo on with X", sessCaller + ": "}
	if got := live.cleared(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("clears = %q, want %q", got, want)
	}
	if _, _, _, prompts, _ := live.snapshot(); len(prompts) != 0 {
		t.Fatalf("typed prompts = %v", prompts)
	}

	outside := tl.Run(Call{Ctx: context.Background(), Session: "0b000000-0000-4000-8000-0000000000aa"}, "clear_session", Args{})
	if !isError(outside) || text(outside) != "Failed to clear session: missing session id" {
		t.Errorf("unknown caller = %q", text(outside))
	}
}

func isError(r *koewire.McpCallResult) bool { return r != nil && r.IsError != nil && *r.IsError }

func text(r *koewire.McpCallResult) string {
	if r == nil || len(r.Content) != 1 || r.Content[0].Text == nil {
		return ""
	}
	return *r.Content[0].Text
}

// A first prompt behind the folder's trust waits in the session's queue:
// the call answers queued; trusted, the queue delivers it with its
// provenance, also after the tools closed (the queue owns it, not the
// call); declined (the agent stops), it is dropped.
func TestFirstPromptBehindFolderTrust(t *testing.T) {
	tl, live, root := newSessionTools(t)
	live.onStart = func(id string) {
		live.update(id, func(s *koewire.Session) { s.Activity = koewire.SessionActivityWaitingFolderTrust })
	}
	res := run(tl, "create_session", Args{"path": filepath.Join(root, "trust"), "prompt": "go"})
	if isError(res) || !strings.Contains(text(res), "First message queued, not delivered yet: session 'trust' is waiting for the user to trust its folder") {
		t.Fatalf("create = %q", text(res))
	}
	tl.Close()
	trusted := "0b000000-0000-4000-8000-0000000000ff"
	if _, _, _, prompts, _ := live.snapshot(); len(prompts) != 0 {
		t.Fatalf("typed behind the folder's trust: %v", prompts)
	}
	live.update(trusted, func(s *koewire.Session) {
		s.Status, s.Activity = koewire.SessionStatusRunning, koewire.SessionActivityIdle
	})
	testutil.Eventually(t, "the first prompt delivered once trusted", 5*time.Second, func() bool {
		_, _, _, prompts, _ := live.snapshot()
		return slices.Equal(prompts, []string{trusted + ": go"})
	})
	live.mu.Lock()
	origin := live.origins[0]
	live.mu.Unlock()
	if origin.Kind != provenance.KindSession || origin.SenderID != sessCaller {
		t.Errorf("origin %+v", origin)
	}
	if res := run(tl, "clear_session", Args{"handoff": "later"}); isError(res) || !strings.HasPrefix(text(res), "Session cleared") {
		t.Errorf("clear after Close = %q", text(res))
	}
}

// Declined: the agent stops, and the queued first prompt is dropped; the
// call's later outcome says so.
func TestFirstPromptDroppedWhenTrustDeclined(t *testing.T) {
	tl, live, root := newSessionTools(t)
	live.onStart = func(id string) {
		live.update(id, func(s *koewire.Session) { s.Activity = koewire.SessionActivityWaitingFolderTrust })
	}
	res := run(tl, "create_session", Args{"path": filepath.Join(root, "trust"), "prompt": "go"})
	if !strings.Contains(text(res), "First message queued") {
		t.Fatalf("create = %q", text(res))
	}
	id := "0b000000-0000-4000-8000-0000000000ff"
	if err := live.Close(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	live.update(id, func(*koewire.Session) {}) // the gate's change after the stop
	tl.Close()
	if _, _, _, prompts, _ := live.snapshot(); len(prompts) != 0 {
		t.Fatalf("typed into a declined session: %v", prompts)
	}
}

// A first prompt goes only when the session's input gate says yes: an
// idle session the user is typing into gets nothing until the gate's
// change signal, then the prompt, with no polling.
func TestFirstPromptWaitsForTheGate(t *testing.T) {
	tl, live, root := newSessionTools(t)
	id := "0b000000-0000-4000-8000-0000000000ff"
	live.onStart = func(id string) {
		live.update(id, func(s *koewire.Session) { s.Status = koewire.SessionStatusRunning })
	}
	live.setTyping(id, true)
	done := make(chan string, 1)
	go func() {
		done <- text(run(tl, "create_session", Args{"path": filepath.Join(root, "typed"), "prompt": "hola"}))
	}()
	testutil.Eventually(t, "the session made", 5*time.Second, func() bool { _, ok := live.Session(id); return ok })
	if _, _, _, prompts, _ := live.snapshot(); len(prompts) != 0 {
		t.Fatalf("typed while the user types: %v", prompts)
	}
	live.setTyping(id, false)
	select {
	case res := <-done:
		if !strings.Contains(res, "First message delivered") {
			t.Fatalf("create = %q", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the gate's change did not deliver the first prompt")
	}
	if _, _, _, prompts, _ := live.snapshot(); !slices.Equal(prompts, []string{id + ": hola"}) {
		t.Fatalf("prompts = %v", prompts)
	}
}

// open_webview and webview_navigate open only http and https URLs.
func TestWebURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://koecode.ai":     true,
		"http://localhost:3000/": true,
		"HTTPS://example.com/a":  true,
		"javascript:alert(1)":    false,
		"file:///etc/passwd":     false,
		"shortcuts://run":        false,
		"https://":               false,
		"":                       false,
	} {
		if got := webURL(raw); got != want {
			t.Errorf("webURL(%q) = %v", raw, got)
		}
	}
}
