// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The session tools. The engine has no windows, so list_sessions has no active
// session (`is_active`). Opening a session moves the user's device to it with
// app.select_session (devices.go).

// Lifecycle starts, stops and deletes sessions for the tools
// (session.Manager), so clients see it as they see session.*.
type Lifecycle interface {
	Create(ctx context.Context, req session.CreateRequest) (session.Record, error)
	Resume(ctx context.Context, id string) error
	Close(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	// RequestClear keeps a clear of the session, with its handoff, in its
	// record and runs it now when the session can take input (true), else
	// at the end of its turn (session.Manager.RequestClear).
	RequestClear(ctx context.Context, id, handoff string) (bool, error)
	// NewProject saves a project with its main session, or nothing
	// (session.Manager.NewProject).
	NewProject(ctx context.Context, req session.NewProjectRequest) (koewire.Project, session.Record, error)
	// NewSessionAgent is the catalogue id of the agent Create gives a
	// session of the project ("": of none) that names none
	// (session.Manager.NewSessionAgent).
	NewSessionAgent(ctx context.Context, projectID string) (string, error)
}

// Input is the sessions' input gate (session.Manager): whether a session
// can take input now and why not, and a wait on its change signal.
type Input interface {
	CanTakeInput(id string) session.InputHolds
	WaitInput(ctx context.Context, id string, done func(session.InputHolds) bool) (session.InputHolds, error)
}

// ReadyTimeout is how long open_session {open: false} and create_session's
// first prompt wait for the agent to be ready: the limit on the call, not a
// retry; the wait itself follows the session's input gate and the first
// prompt's outcome.
var ReadyTimeout = 45 * time.Second

// HandoffPrefix heads clear_session's handoff in the fresh conversation
// (session_handoff_prefix). It is the agent's input, in English as every
// text of the tools.
const HandoffPrefix = "We are continuing the previous session's work in a clean context. Handoff:"

func (t *Tools) addSessionTools() {
	sessions := unless("sessions are not available", t.sessionsReady)
	lifecycle := unless("sessions are not available", t.lifecycleReady)
	t.funcs["list_sessions"] = tool("list_sessions", toolSpec{unavailable: sessions, failed: heading("Failed to list sessions: ")}, t.listSessions)
	t.funcs["open_session"] = tool("open_session", toolSpec{required: []string{"session"}, unavailable: lifecycle,
		failed: func(args Args) string {
			if openArg(args) {
				return "Failed to switch session: "
			}
			return "Failed to start session: "
		}}, t.openSession)
	t.funcs["create_session"] = tool("create_session", toolSpec{required: []string{"path"}, unavailable: lifecycle,
		failed: heading("Failed to create session: ")}, t.createSession)
	t.funcs["delete_session"] = tool("delete_session", toolSpec{required: []string{"session"}, unavailable: lifecycle,
		failed: heading("Failed to delete session: ")}, t.deleteSession)
	t.funcs["stop_session"] = tool("stop_session", toolSpec{required: []string{"session"}, unavailable: lifecycle,
		failed: heading("Failed to stop session: ")}, t.stopSession)
	t.funcs["clear_session"] = tool("clear_session", toolSpec{unavailable: lifecycle, failed: heading("Failed to clear session: ")}, t.clearSession)
}

// sessionsReady says whether the session tools can run.
func (t *Tools) sessionsReady() bool { return t.deps.Sessions != nil }

func (t *Tools) lifecycleReady() bool { return t.deps.Sessions != nil && t.deps.Lifecycle != nil }

type projectIndex map[string]koewire.Project

func (projects projectIndex) Project(id string) (koewire.Project, bool) {
	p, ok := projects[ids.Norm(id)]
	return p, ok
}

// projectsByID reads one snapshot for a whole list.
func (t *Tools) projectsByID() projectIndex {
	all := t.deps.Sessions.Projects()
	projects := make(projectIndex, len(all))
	for _, p := range all {
		projects[ids.Norm(p.ID)] = p
	}
	return projects
}

// MARK: - list_sessions

func (t *Tools) listSessions(_ Call, _ Args) (*koewire.McpCallResult, error) {
	all, waits := t.deps.Sessions.SessionWaits()
	if len(all) == 0 {
		return Text("No sessions found."), nil
	}
	projects := t.projectsByID()
	since := waitDates(all, waits)
	order := orderedByWait(all, since)
	rank := map[string]int{}
	for i, id := range order {
		rank[id] = i + 1
	}
	// No window, no active session: the next one is the one waiting longest.
	next := ""
	if len(order) > 0 {
		next = order[0]
	}
	out := make([]map[string]any, 0, len(all))
	for _, s := range all {
		d := map[string]any{
			"id":         s.ID,
			"name":       s.Name,
			"type":       string(s.Kind),
			"path":       s.FullPath,
			"is_running": isRunning(s),
		}
		addState(d, s)
		// Koe is marked, for every caller.
		if s.IsOrchestrator {
			d["is_orchestrator"] = true
		}
		if s.ProjectID != nil {
			if p, ok := projects.Project(*s.ProjectID); ok {
				d["project"] = p.Name
				if isMainOf(p, s.ID) {
					d["is_main"] = true
				}
			}
		}
		if r, ok := rank[s.ID]; ok {
			d["needs_attention"] = true
			addAttention(d, session.AttentionOf(s))
			d["attention_rank"] = r
			d["waiting_since"] = isoTime(since[s.ID])
			if s.ID == next {
				d["is_next_needing_attention"] = true
			}
		}
		out = append(out, d)
	}
	return Text(jsonText(out)), nil
}

// Open sessions are available to callers even before their process starts.
func isRunning(s koewire.Session) bool { return s.Status != koewire.SessionStatusStopped }

func isMainOf(p koewire.Project, sessionID string) bool {
	return p.MainSessionID != nil && strings.EqualFold(*p.MainSessionID, sessionID)
}

// attentionReason is why a session needs someone, in the tools' words
// (session.AttentionOf, the classifier's answer): permission, question,
// blocked or turn_ended (the agent ended its turn and waits for a reply);
// "" when nothing.
func attentionReason(s koewire.Session) string {
	return attentionWord(session.AttentionOf(s).Kind)
}

func attentionWord(k session.AttentionKind) string {
	switch k {
	case session.AttentionPermission:
		return "permission"
	case session.AttentionQuestion:
		return "question"
	case session.AttentionBlocked:
		return "blocked"
	case session.AttentionTurnEnded:
		return "turn_ended"
	}
	return ""
}

// addAttention adds to d why its session needs someone (attention_reason)
// and, for a block, why it is blocked (block_reason, when the engine knows
// it for certain) and when the agent said it can be used again (retry_at).
func addAttention(d map[string]any, a session.Attention) {
	d["attention_reason"] = attentionWord(a.Kind)
	if a.Kind != session.AttentionBlocked || a.Wait == nil {
		return
	}
	if a.Wait.Reason != nil {
		d["block_reason"] = string(*a.Wait.Reason)
	}
	if a.Wait.RetryAt != nil {
		d["retry_at"] = isoTime(*a.Wait.RetryAt)
	}
}

// waitDates is the date since when each session needs someone, in unix
// ms (session.AttentionOf): a wait since the transition into it
// (Session.waiting_since, stamped by the session layer; waits, read with
// the sessions, for one that does not carry it), a turn that ended since
// awaiting_reply_since.
func waitDates(sessions []koewire.Session, waits map[string]time.Time) map[string]int64 {
	out := map[string]int64{}
	for _, s := range sessions {
		switch a := session.AttentionOf(s); {
		case a.Kind == session.AttentionNone:
		case !a.Since.IsZero():
			out[s.ID] = a.Since.UnixMilli()
		default:
			if at, ok := waits[s.ID]; ok {
				out[s.ID] = at.UnixMilli()
			}
		}
	}
	return out
}

// orderedByWait are the sessions that wait, longest first; same date, the
// list's order (sessions come sorted), then the id.
func orderedByWait(sessions []koewire.Session, since map[string]int64) []string {
	type cand struct {
		id    string
		since int64
		pos   int
	}
	var cands []cand
	for i, s := range sessions {
		// Every session that needs someone waits, also a stopped one the
		// engine keeps blocked (its agent ended on its own, its plans need
		// something).
		if v, ok := since[s.ID]; ok {
			cands = append(cands, cand{s.ID, v, i})
		}
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].since != cands[j].since {
			return cands[i].since < cands[j].since
		}
		if cands[i].pos != cands[j].pos {
			return cands[i].pos < cands[j].pos
		}
		return cands[i].id < cands[j].id
	})
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.id
	}
	return out
}

// MARK: - lookups

// findSession finds the session open_session names: UUID; else exact name,
// then a partial one, regardless of case, main sessions first.
func (t *Tools) findSession(query string) (koewire.Session, bool) {
	all := t.deps.Sessions.Sessions()
	main := map[string]bool{}
	for _, p := range t.deps.Sessions.Projects() {
		if p.MainSessionID != nil {
			main[strings.ToLower(*p.MainSessionID)] = true
		}
	}
	ordered := make([]koewire.Session, 0, len(all))
	for _, s := range all {
		if main[s.ID] {
			ordered = append(ordered, s)
		}
	}
	for _, s := range all {
		if !main[s.ID] {
			ordered = append(ordered, s)
		}
	}
	return findByRefOrPart(ordered, query, idOfSession, nameOfSession)
}

// findSessionStrict finds a session by UUID or exact name, regardless of
// case.
func (t *Tools) findSessionStrict(query string) (koewire.Session, bool) {
	return findByRef(t.deps.Sessions.Sessions(), query, idOfSession, nameOfSession)
}

// findProjectStrict: UUID or exact name, regardless of case.
func (t *Tools) findProjectStrict(query string) (koewire.Project, bool) {
	return findByRef(t.deps.Sessions.Projects(), query, idOfProject, nameOfProject)
}

// projectContaining is Project.containing: the project whose root holds
// dir, the deepest one when several do.
func (t *Tools) projectContaining(dir string) (koewire.Project, bool) {
	var best koewire.Project
	found := false
	for _, p := range t.deps.Sessions.Projects() {
		if p.RootDirectory == nil || *p.RootDirectory == "" {
			continue
		}
		root := filepath.Clean(*p.RootDirectory)
		if !platform.Within(root, dir) {
			continue
		}
		if !found || len(root) > len(filepath.Clean(*best.RootDirectory)) {
			best, found = p, true
		}
	}
	return best, found
}

// isMain says whether s is its project's main session, and names that
// project.
func (t *Tools) isMain(s koewire.Session) (koewire.Project, bool) {
	if s.ProjectID == nil {
		return koewire.Project{}, false
	}
	p, ok := t.deps.Sessions.Project(*s.ProjectID)
	return p, ok && isMainOf(p, s.ID)
}

// MARK: - readiness

// readiness is how a wait for an agent ended.
type readiness int

const (
	ready readiness = iota
	awaitingFolderTrust
	awaitingDialog
	notReady
)

// waitReady waits until the session's input gate says yes (ready), shows its
// folder's trust or another dialog of the CLI, the session stops or is gone,
// or ReadyTimeout passes (reason says why). It wakes on the gate's change
// signal, never on a clock.
func (t *Tools) waitReady(ctx context.Context, s koewire.Session) (readiness, string) {
	if t.deps.Input == nil {
		return notReady, "the sessions' input gate is not available"
	}
	ctx, cancel := context.WithTimeout(ctx, ReadyTimeout)
	defer cancel()
	defer context.AfterFunc(t.ctx, cancel)()
	h, err := t.deps.Input.WaitInput(ctx, s.ID, func(h session.InputHolds) bool {
		return h.OK() || h.Has(session.HoldStartupDialog|session.HoldAgentDialog|session.HoldNotRunning|session.HoldStopped|session.HoldStartFailed)
	})
	return t.readinessOf(s, h, err)
}

// readinessOf is what the holds h of the session s, waited for until err,
// say of its readiness.
func (t *Tools) readinessOf(s koewire.Session, h session.InputHolds, err error) (readiness, string) {
	switch {
	case err == nil && h.OK():
		return ready, ""
	case err == nil && h.Has(session.HoldStartupDialog):
		return awaitingFolderTrust, folderTrustExplanation(s.Name)
	case err == nil && h.Has(session.HoldAgentDialog):
		return awaitingDialog, dialogExplanation(s.Name)
	}
	now, alive := t.deps.Sessions.Session(s.ID)
	if !alive {
		return notReady, fmt.Sprintf("session '%s' was deleted", s.Name)
	}
	if err == nil {
		return notReady, fmt.Sprintf("session '%s' stopped before it was ready", s.Name)
	}
	return notReady, notReadyExplanation(now)
}

// notReadyExplanation is why the session s did not become ready within
// ReadyTimeout, from its classified state: what it waits for, with where
// that is known from, or that nothing the agent reports explains the
// wait.
func notReadyExplanation(s koewire.Session) string {
	head := fmt.Sprintf("session '%s' did not become ready in %d s", s.Name, int(ReadyTimeout/time.Second))
	if w := session.WaitingFor(s); w != nil {
		return fmt.Sprintf("%s: it is %s, waiting for %s (%s). Ask the user to open that session and answer it, then try again.",
			head, session.StateName(s), waitWords(w), signalWords(w.Signal))
	}
	return fmt.Sprintf("%s: its state is %s, and nothing its agent reports explains why it does not take input. Ask the user to look at that session, then try again.",
		head, session.StateName(s))
}

func dialogExplanation(name string) string {
	return fmt.Sprintf("session '%s' is waiting for the user to answer a question of Claude Code in its terminal. Ask the user to open that session and answer it, then try again.", name)
}

func folderTrustExplanation(name string) string {
	return fmt.Sprintf("session '%s' is waiting for the user to trust its folder in its terminal (Claude Code asks this the first time a git repository is opened). The session shows in the user's needs-you inbox and the user got a notification; ask them to accept it in that session's terminal.", name)
}

// MARK: - open_session

// openArg is open_session's `open`: true unless it says otherwise.
func openArg(args Args) bool {
	if v, ok := args.boolOK("open"); ok {
		return v
	}
	return true
}

func (t *Tools) openSession(c Call, args Args) (*koewire.McpCallResult, error) {
	query, open := args.str("session"), openArg(args)
	s, ok := t.findSession(query)
	if !ok {
		return nil, toolFailure("session not found: " + query)
	}
	// Koe opening it puts its footprint, by the rule of Koe's step: one the user took is
	// refused outside a turn the user opened.
	koe := t.isKoe(c)
	if koe {
		if out := t.deps.KoeSends.CheckFootprint(t.footprintRequest(c, s, autonomy.ActionOpenSession)); out.Refusal != "" {
			return nil, toolFailure(out.Refusal + ". The attempt is recorded in the user's log.")
		}
	}
	wasRunning := isRunning(s)
	if !wasRunning {
		if err := t.deps.Lifecycle.Resume(c.Ctx, s.ID); err != nil && !errors.Is(err, session.ErrRunning) {
			return nil, toolFailure(fmt.Sprintf("could not start session '%s': %v", s.Name, err))
		}
	}
	if koe {
		t.deps.KoeSends.PutFootprint(t.footprintRequest(c, s, autonomy.ActionOpenSession))
	}
	if !open {
		if s.Dormant != nil && *s.Dormant {
			return Text(fmt.Sprintf("Session %s is open. Its agent starts on delivery. You can send_message it.", s.Name)), nil
		}
		// Background start: the call returns once the agent can take a
		// message right away.
		if s.Kind == koewire.SessionKindAgent {
			if r, why := t.waitReady(c.Ctx, s); r != ready {
				return nil, toolFailure(why)
			}
		}
		if wasRunning {
			return Text(fmt.Sprintf("Session %s is running and ready; the user's screen did not change. You can send_message it.", s.Name)), nil
		}
		return Text(fmt.Sprintf("Session %s started in the background and is ready; the user's screen did not change. You can send_message it.", s.Name)), nil
	}
	// It says it switched only when an app where the user is showed the session.
	if !t.selectOnDevice(c, s.ID) {
		return Text(fmt.Sprintf("Session %s is running, but the user's screen did not change: no app where the user is could show it.\n%s",
			s.Name, deviceSwitched(false))), nil
	}
	return Text("Switched to session: " + s.Name + "\n" + deviceSwitched(true)), nil
}

// replyNote is how Koe learns a session's reply to what it sent it: the
// session has Koe's footprint, so its questions, blocks and the end of its
// turn reach Koe.
const replyNote = "The session has your footprint: its questions, its blocks and the end of its turn reach you. release_session when you no longer supervise it."

// MARK: - create_session

func (t *Tools) createSession(c Call, args Args) (*koewire.McpCallResult, error) {
	rawPath := args.str("path")
	projectQuery := args.str("project")
	expanded := platform.ExpandHome(rawPath)
	if !filepath.IsAbs(expanded) {
		p, ok := t.findProjectStrict(projectQuery)
		if projectQuery == "" || !ok || p.RootDirectory == nil || *p.RootDirectory == "" {
			return nil, toolFailure("path must be absolute (or start with ~), or relative to the root folder of an existing project passed in `project`: " + rawPath)
		}
		expanded = filepath.Join(*p.RootDirectory, expanded)
	}
	dir := filepath.Clean(expanded)

	// A project it names that does not exist is made with this session
	// as its main one (session.Manager.NewProject), which makes the folder
	// once all of it is valid: a refusal leaves nothing.
	var project *koewire.Project
	newProject := false
	if projectQuery != "" {
		if p, ok := findProject(t.deps.Sessions.Projects(), projectQuery); ok {
			project = &p
		} else {
			newProject = true
		}
	} else if p, ok := t.projectContaining(dir); ok {
		// Without its project a session gets no project skills or notes.
		project = &p
	}
	projectID := ""
	if project != nil {
		projectID = project.ID
	}
	// The agent and the model before anything is made: one that cannot be
	// had creates nothing, neither the folder nor the project.
	agent, model, err := t.sessionAgent(c.Ctx, projectID, args.str("agent"), args.str("model"))
	if err != nil {
		return nil, err
	}

	createdDirectory := false
	if fi, err := os.Stat(dir); err == nil {
		if !fi.IsDir() {
			return nil, toolFailure("path is a file, not a directory: " + dir)
		}
	} else {
		if !newProject {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, toolFailure("could not create directory: " + err.Error())
			}
		}
		createdDirectory = true
	}

	// Several sessions on one folder are fine, but the agent is told.
	var duplicate *koewire.Session
	for _, s := range t.deps.Sessions.Sessions() {
		if filepath.Clean(s.FullPath) == dir {
			s := s
			duplicate = &s
			break
		}
	}

	req := session.CreateRequest{Cwd: dir, Agent: agent, Model: model, Name: args.str("name")}
	var rec session.Record
	if newProject {
		created, main, err := t.deps.Lifecycle.NewProject(c.Ctx, session.NewProjectRequest{Name: projectQuery, Root: dir, MakeRoot: true, Main: req, Start: true})
		if main.ID() == "" {
			return nil, toolFailure("could not create project: " + err.Error())
		}
		if err != nil {
			return nil, toolFailure(notStarted(main, fmt.Sprintf(" as the main session of the new project '%s'", created.Name), err))
		}
		project, rec = &created, main
	} else {
		req.ProjectID = projectID
		if rec, err = t.deps.Lifecycle.Create(c.Ctx, req); err != nil {
			if rec.ID() == "" {
				return nil, toolFailure(err.Error())
			}
			return nil, toolFailure(notStarted(rec, "", err))
		}
	}
	s, _ := t.deps.Sessions.Session(rec.ID())
	if t.isKoe(c) {
		// A session Koe creates carries its footprint, prompt or not.
		t.deps.KoeSends.PutFootprint(t.footprintRequest(c, s, autonomy.ActionCreateSession))
	}

	lines := []string{
		"Session created and launched: " + s.Name,
		"Path: " + dir,
		"ID: " + s.ID,
	}
	if project != nil {
		lines = append(lines, "Project: "+project.Name)
	}
	if agent != "" {
		lines = append(lines, "Agent: "+agent)
	}
	if model != "" {
		lines = append(lines, "Model: "+model)
	}
	if createdDirectory {
		lines = append(lines, "The folder did not exist and was created.")
	}
	if duplicate != nil {
		lines = append(lines, fmt.Sprintf("Note: another session ('%s') already uses this folder.", duplicate.Name))
	}
	// The user moves to the new session unless `open: false`. The
	// orchestrator stays in front: it announces the new session and only
	// moves the user there when asked (`open: true`).
	open := c.Role != catalog.RoleOrchestrator
	if v, ok := args.boolOK("open"); ok {
		open = v
	}
	lines = append(lines, deviceSwitched(open && t.selectOnDevice(c, s.ID)))
	if prompt := strings.TrimSpace(args.str("prompt")); prompt != "" {
		first, done, refusal := t.firstPromptOrigin(c, prompt)
		delivery := "not sent: " + refusal
		if refusal == "" {
			// Koe's first prompt keeps whether the user opened Koe's turn,
			// so taking the session over drops it only when not.
			userTurn := t.isKoe(c) && t.koeFootprintTurn(c.Session)
			delivery = t.deliverFirstPrompt(c.Ctx, s, first, userTurn, done)
		} else {
			done(s, delivery)
		}
		if delivery == "sent" {
			lines = append(lines, "First message delivered; the session is working on it.")
		} else {
			lines = append(lines, "First message "+delivery)
		}
	}
	return Text(strings.Join(lines, "\n")), nil
}

// notStarted is create_session's failure for a session it saved (where
// says how, after its name) whose agent did not start: the session stays,
// so a retry opens it instead of creating another.
func notStarted(rec session.Record, where string, err error) string {
	return fmt.Sprintf("session '%s' (%s) was created%s, but its agent did not start: %v. It stays: open_session it once that is fixed, instead of creating another.",
		rec.Session.Name, rec.ID(), where, err)
}

// firstPromptReason is the reason Koe's log gives for the first message of
// a session Koe created.
const firstPromptReason = "the first message of a session Koe created"

// firstPromptOrigin is the first message of a session created by the
// caller c, with its provenance: another session's message from a
// session (never the user's word), the user's word from Koe (recorded in
// the user's log, which done completes with what became of it), and the
// user's own prompt from no session (the user's terminal or a device).
// refusal is why it may not go at all (Koe paused).
func (t *Tools) firstPromptOrigin(c Call, text string) (d session.Delivery, done func(koewire.Session, string), refusal string) {
	switch {
	case c.Session == "":
		return session.Delivery{Text: text}, func(koewire.Session, string) {}, ""
	case c.Role == catalog.RoleOrchestrator && t.deps.KoeSends != nil:
		k := t.deps.KoeSends.BeginKoeSend(autonomy.KoeSendRequest{Text: text, Reason: firstPromptReason, ByUser: t.turnByUser(c.Session),
			FootprintTurn: t.koeFootprintTurn(c.Session)})
		return session.Delivery{Text: text, Origin: k.Origin()}, func(target koewire.Session, res string) {
			switch {
			case res == "sent":
				k.Done(target, autonomy.OutcomeSent, "")
			case strings.HasPrefix(res, "queued"):
				k.Done(target, autonomy.OutcomeQueued, "")
			default:
				k.Done(target, autonomy.OutcomeRefused, res)
			}
		}, k.Refusal()
	}
	name := ""
	if s, ok := t.deps.Sessions.Session(c.Session); ok {
		name = s.Name
	}
	return session.Delivery{Text: text, Origin: provenance.Session(ids.Norm(c.Session), name)}, func(koewire.Session, string) {}, ""
}

// deliverFirstPrompt sends a new session its first prompt: "sent", or why
// not, also told to done. While the folder waits to be trusted the message
// stays queued until the user answers, with no expiry, and done hears
// what became of it then.
func (t *Tools) deliverFirstPrompt(ctx context.Context, s koewire.Session, d session.Delivery, userTurn bool, done func(koewire.Session, string)) string {
	res := t.firstPrompt(ctx, s, d, userTurn, done)
	if !strings.HasPrefix(res, "queued") {
		done(s, res)
	}
	return res
}

// firstPrompt queues d as session s's first prompt and waits, on events
// and up to ReadyTimeout, for whichever comes first: its outcome; the
// session's input gate showing its folder's trust or another dialog
// (queued: done hears the outcome later); the deadline, which takes it
// back out of the queue unless it is being delivered.
func (t *Tools) firstPrompt(ctx context.Context, s koewire.Session, d session.Delivery, userTurn bool, done func(koewire.Session, string)) string {
	if t.deps.Messages == nil || t.deps.Input == nil {
		return "not sent: the delivery queue is not available"
	}
	id := ids.UUID()
	out, forget := t.deps.Messages.Await(id)
	r := t.deps.Messages.Post(messages.Entry{ID: id, Target: s.ID, Text: d.Text, Kind: messages.KindFirstPrompt, Origin: d.Origin,
		UserTurn: userTurn})
	if r.Outcome == messages.Rejected {
		forget()
		if r.Reason == messages.ReasonUnknown {
			return fmt.Sprintf("not sent: session '%s' was deleted", s.Name)
		}
		if r.Reason == messages.ReasonNotSaved {
			return "not sent: " + r.Detail
		}
		return "not sent: the session is not running"
	}
	wctx, cancel := context.WithTimeout(ctx, ReadyTimeout)
	defer cancel()
	defer context.AfterFunc(t.ctx, cancel)()
	gate := make(chan session.InputHolds, 1)
	go func() {
		h, err := t.deps.Input.WaitInput(wctx, s.ID, func(h session.InputHolds) bool {
			return h.Has(session.HoldStartupDialog | session.HoldAgentDialog)
		})
		if err == nil {
			gate <- h
		}
	}()
	later := func() {
		t.background(func() {
			defer forget()
			select {
			case rep := <-out:
				res := firstPromptOutcome(rep)
				if !rep.Delivered {
					t.log.Warn("first message not delivered", "session", s.ID, "why", rep.Why)
				}
				done(s, res)
			case <-t.ctx.Done():
			}
		})
	}
	select {
	case rep := <-out:
		return firstPromptOutcome(rep)
	case h := <-gate:
		why := dialogExplanation(s.Name)
		if h.Has(session.HoldStartupDialog) {
			why = folderTrustExplanation(s.Name)
		}
		later()
		return "queued, not delivered yet: " + why + " The message will be delivered as soon as the session can take it (for up to an hour)."
	case <-wctx.Done():
	}
	// The deadline: back out of the queue, unless its delivery began, whose
	// outcome the delivery's own deadline bounds.
	taken, err := t.deps.Messages.Withdraw(s.ID, func(e messages.Entry) bool { return e.ID == id })
	if err != nil {
		later()
		return "queued, not delivered yet: it could not be taken back, so it may still be delivered: " + err.Error()
	}
	if len(taken) > 0 {
		forget()
		_, why := t.readinessOf(s, t.deps.Input.CanTakeInput(s.ID), wctx.Err())
		return "not sent: " + why
	}
	select {
	case rep := <-out:
		return firstPromptOutcome(rep)
	case <-t.ctx.Done():
		forget()
		return "queued, not delivered yet: the engine is stopping"
	}
}

// firstPromptOutcome is what became of a first prompt, as the tools say it.
func firstPromptOutcome(r messages.Report) string {
	if r.Delivered {
		return "sent"
	}
	return "not sent: " + r.Why
}

// MARK: - delete_session

func (t *Tools) deleteSession(c Call, args Args) (*koewire.McpCallResult, error) {
	query := args.str("session")
	// Strict: a partial match could hit the wrong session.
	s, ok := t.findSessionStrict(query)
	if !ok {
		var candidates []string
		lowered := strings.ToLower(query)
		for _, s := range t.deps.Sessions.Sessions() {
			if strings.Contains(strings.ToLower(s.Name), lowered) {
				candidates = append(candidates, fmt.Sprintf("'%s' (%s)", s.Name, s.ID))
			}
		}
		if len(candidates) == 0 {
			return nil, toolFailure("session not found: " + query)
		}
		return nil, toolFailure(fmt.Sprintf("no exact match for '%s'; deletion requires the exact name or UUID. Candidates: %s", query, strings.Join(candidates, ", ")))
	}
	// The agent's CLI would die before delivering this call's result.
	if strings.EqualFold(s.ID, c.Session) {
		return nil, toolFailure("cannot delete the session this agent is running in — do it from another session or ask the user")
	}
	if p, ok := t.isMain(s); ok {
		return nil, toolFailure(fmt.Sprintf("'%s' is the main session of project '%s': it goes with the project (delete_project), it cannot be deleted alone", s.Name, p.Name))
	}
	if err := t.deps.Lifecycle.Delete(c.Ctx, s.ID); err != nil {
		return nil, toolFailure(err.Error())
	}
	return Text(fmt.Sprintf("Session deleted: %s. The project folder was not modified.", s.Name)), nil
}

// MARK: - stop_session

func (t *Tools) stopSession(c Call, args Args) (*koewire.McpCallResult, error) {
	query := args.str("session")
	s, ok := t.findSessionStrict(query)
	if !ok {
		return nil, toolFailure(fmt.Sprintf("session not found: %s (use UUID or exact name from list_sessions)", query))
	}
	if strings.EqualFold(s.ID, c.Session) {
		return nil, toolFailure("cannot stop the session this agent is running in — do it from another session or ask the user")
	}
	if !isRunning(s) {
		return Text(fmt.Sprintf("Session %s was already stopped.", s.Name)), nil
	}
	if force := args.flag("force"); !force {
		if busy := session.BusyReason(s); busy != "" {
			return nil, toolFailure(fmt.Sprintf("'%s' is %s; stopping it now would cut that off. Wait until it is idle (get_sessions_overview), or tell the user and pass force: true only if they confirm.", s.Name, busy))
		}
	}
	if err := t.deps.Lifecycle.Close(c.Ctx, s.ID); err != nil {
		if errors.Is(err, session.ErrNotRunning) {
			return Text(fmt.Sprintf("Session %s was already stopped.", s.Name)), nil
		}
		return nil, toolFailure(err.Error())
	}
	if t.deps.KoeSends != nil && t.isKoe(c) {
		t.deps.KoeSends.KoeActed(s.ID, "stop_session")
	}
	return Text(fmt.Sprintf("Session stopped: %s. It stays saved with its conversation; open_session resumes it.", s.Name)), nil
}

// MARK: - clear_session

func (t *Tools) clearSession(c Call, args Args) (*koewire.McpCallResult, error) {
	s, ok := t.deps.Sessions.Session(c.Session)
	if !ok {
		return nil, toolFailure("missing session id")
	}
	handoff := strings.TrimSpace(args.str("handoff"))
	// The agent calls this mid-turn: the clear is kept in the session's
	// record and runs through the engine's clear (no prompt, the usage
	// reset, context_cleared) when the turn ends; the handoff then goes as
	// the app's message, the fresh conversation's first. At idle it runs
	// now.
	text := ""
	if handoff != "" {
		// The session wrote it: it cannot pass for the engine's [KoeCode]
		// header in its fresh conversation.
		text = provenance.AppMessagePrefix + HandoffPrefix + "\n\n" + provenance.Neutralize(handoff)
	}
	cleared, err := t.deps.Lifecycle.RequestClear(c.Ctx, s.ID, text)
	if err != nil {
		return nil, toolFailure(err.Error())
	}
	switch {
	case cleared && handoff == "":
		return Text("Session cleared. Conversation history has been reset."), nil
	case cleared:
		return Text("Session cleared. Conversation history has been reset; your handoff will be the first message of the fresh conversation."), nil
	case handoff == "":
		return Text("Clear queued: it runs when your turn ends. End your turn now with a one-line note to the user."), nil
	}
	return Text("Clear queued: it runs when your turn ends, and your handoff will be the first message of the fresh conversation. End your turn now with a one-line note to the user."), nil
}
