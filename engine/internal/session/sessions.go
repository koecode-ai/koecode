// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/projecticons"
)

// sessionTable holds the current Session of every saved session and the
// revisions of the projects: the core's copy, from which every
// session.upsert, session.patch and project.upsert is published. Its mutex
// also orders the publications, so revisions reach the bus in order.
type sessionTable struct {
	mu       sync.Mutex
	sessions map[string]*koewire.Session
	projRev  map[string]int64
	// attention is the route of each session's attention event
	// (routeAttentionLocked), saved in its record on every change.
	attention map[string]*attentionRoute
	// routeSaves are the routes changed and not yet written to their
	// records (saveRouteLocked), the latest of each session: writing the
	// registry waits on its file, so they are written after the table's
	// lock is released (flushRoutes).
	routeSaves map[string]SavedAttention
	// routeWriting are the routes flushRoutes is writing now.
	routeWriting map[string]SavedAttention
	// saveMu is held by whoever writes routeSaves, so the writes of one
	// session's route reach the registry in the order they were made.
	saveMu sync.Mutex
}

// dateWait dates session s's wait for the user (Session.waiting_since,
// unix ms): noted at now when it starts waiting (state waiting_for_user),
// kept while it waits, whatever its kind becomes, and dropped when it
// stops. Every change of a Session passes here, under the table's lock and
// before the change is published, so the date is the change's, not the
// time someone first asked, and the patch that brings the wait brings its
// date. s carries the date it had (apply's copy, or the Session it
// replaces). A wait for a block that says when it began (a block the
// engine keeps, the agent's retry: SessionWait.since) is dated then, so
// its date does not change when the engine restarts.
func (t *sessionTable) dateWait(s *koewire.Session, now func() time.Time) {
	if classOf(*s).State != koewire.SessionStateWaitingForUser {
		s.WaitingSince = nil
		return
	}
	if w := s.WaitingFor; w != nil && w.Since != nil {
		s.WaitingSince = new(*w.Since)
		return
	}
	if s.WaitingSince == nil {
		s.WaitingSince = new(now().UnixMilli())
	}
}

// sameID compares two ids whatever their case (the registry holds lower
// case since version 2; callers may pass upper case).
func sameID(a, b string) bool { return strings.EqualFold(a, b) }

// loadSessions fills the table from the registry.
func (m *Manager) loadSessions() {
	m.tab.sessions = map[string]*koewire.Session{}
	m.tab.projRev = map[string]int64{}
	for _, r := range m.store.Sessions() {
		s := recordSession(r, planNeed{})
		s.Rev = 1
		m.tab.dateWait(&s, m.cfg.Now)
		m.routeAttentionLocked(&s)
		m.tab.sessions[s.ID] = &s
	}
	for _, p := range m.store.Projects() {
		m.tab.projRev[ids.Norm(p.ID)] = 1
	}
	m.flushRoutes()
}

// sessionTopic is the topic of a session's events.
func sessionTopic(s *koewire.Session) Topic {
	t := SessionTopic(s.ID)
	if s.ProjectID != nil {
		t.ProjectID = *s.ProjectID
	}
	return t
}

// apply is the only way the core changes a Session: fn changes a copy; when
// something changed, rev goes up and session.patch is published with just
// that (changes and unset). It reports whether it published. Unknown
// sessions are ignored.
func (m *Manager) apply(id string, fn func(*koewire.Session)) bool {
	id = ids.Norm(id)
	defer m.flushRoutes() // after the table's lock is released
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	cur := m.tab.sessions[id]
	if cur == nil {
		return false
	}
	next := cloneSession(cur)
	fn(&next)
	next.ID, next.Rev = cur.ID, cur.Rev
	next.WaitingSince = clonePtr(cur.WaitingSince)
	m.tab.dateWait(&next, m.cfg.Now)
	m.routeAttentionLocked(&next)
	changes, unset, changed := diffSession(cur, &next)
	if !changed {
		return false
	}
	next.Rev++
	m.tab.sessions[id] = &next
	m.bus.publish(Event{Topic: sessionTopic(&next), Time: m.cfg.Now(), Frame: &koewire.SessionPatch{
		SessionID: id, Rev: next.Rev, Changes: changes, Unset: unset,
	}})
	return true
}

// UpdateSaved is the only way to change a saved session: fn changes its
// Record under the registry's lock and reports whether it changed it; when
// it did, the record is saved (UpdatedAt set) and its saved fields reach
// the session's Session (syncSaved). It reports whether fn changed the
// record; ErrNotFound for an unknown id.
func (m *Manager) UpdateSaved(id string, fn func(*Record) bool) (bool, error) {
	changed, err := m.store.UpdateSession(id, fn)
	if err != nil || !changed {
		return false, err
	}
	m.syncSaved(id)
	return true, nil
}

// syncSaved copies the saved fields of the session's record into its
// Session through apply, which publishes session.patch when one of them
// changed. The record is read under the table's lock, so two changes at
// once reach the table in the order they reached the registry.
func (m *Manager) syncSaved(id string) {
	m.apply(id, func(s *koewire.Session) {
		if r, ok := m.store.Session(id); ok {
			saved := recordSession(r, planNeed{})
			copySaved(s, &saved)
		}
	})
}

// copySaved copies into s the fields of from that the registry keeps
// (savedSessionKeys), sharing no memory with from.
func copySaved(s, from *koewire.Session) {
	s.ID = from.ID
	s.Name = from.Name
	s.Kind = from.Kind
	s.ProjectID = clonePtr(from.ProjectID)
	s.Path = from.Path
	s.FullPath = from.FullPath
	s.SortOrder = from.SortOrder
	s.TaskArea = clonePtr(from.TaskArea)
	s.IsOrchestrator = from.IsOrchestrator
	s.Provider = clonePtr(from.Provider)
	s.ProviderCapabilities = slices.Clone(from.ProviderCapabilities)
	s.AwaitingReplySince = clonePtr(from.AwaitingReplySince)
	s.Agent = clonePtr(from.Agent)
	s.PermissionMode = clonePtr(from.PermissionMode)
	s.PermissionModeSaved = clonePtr(from.PermissionModeSaved)
	s.KoeFootprint = clonePtr(from.KoeFootprint)
	s.KoeFootprintAt = clonePtr(from.KoeFootprintAt)
	s.AgentTerminalOpenOn = clonePtr(from.AgentTerminalOpenOn)
}

// SetVoiceVocabulary makes v the session's voice vocabulary
// (Session.voice_vocabulary), which only the vocabulary follower sets: the
// registry does not keep it, it is worked out again at every start. The
// session.patch goes out only when v differs from the one it had; it
// reports whether it did. An unknown session is ignored.
func (m *Manager) SetVoiceVocabulary(id string, v koewire.VoiceVocabulary) bool {
	return m.apply(id, func(s *koewire.Session) { s.VoiceVocabulary = cloneVoiceVocabulary(&v) })
}

// SetQueuedMessages makes n the number of messages waiting to reach the
// session (Session.queued_messages: absent for none), which only the
// messages service sets, after each change of the session's queue: it is
// live state, never saved. The session.patch goes out only when n differs
// from the count it had; it reports whether it did. An unknown session is
// ignored.
func (m *Manager) SetQueuedMessages(id string, n int) bool {
	return m.apply(id, func(s *koewire.Session) {
		s.QueuedMessages = nil
		if n > 0 {
			c := int64(n)
			s.QueuedMessages = &c
		}
	})
}

// SetWebView shows w next to the session's chat, or stops showing a page when
// w is nil (session.set_web_view). The page only lives in memory; every
// client sees it in Session.web_view through session.patch. An unknown
// session is ErrNotFound.
func (m *Manager) SetWebView(id string, w *koewire.WebView) error {
	if _, ok := m.Session(id); !ok {
		return ErrNotFound
	}
	m.apply(id, func(s *koewire.Session) { s.WebView = clonePtr(w) })
	return nil
}

// upsertSession makes s the session's current Session (rev one above the
// one it replaces) and publishes it whole with session.upsert. Its
// voice_vocabulary is the vocabulary follower's alone (SetVoiceVocabulary):
// a Session that replaces another keeps the one it had, so a reopening
// does not drop it for a moment, and a new session has none until the
// follower's session.patch.
func (m *Manager) upsertSession(s koewire.Session) {
	s.ID = ids.Norm(s.ID)
	defer m.flushRoutes() // after the table's lock is released
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	if cur := m.tab.sessions[s.ID]; cur != nil {
		s.Rev = cur.Rev + 1
		s.VoiceVocabulary = cloneVoiceVocabulary(cur.VoiceVocabulary)
		// The messages service owns the count of the session's queue.
		s.QueuedMessages = clonePtr(cur.QueuedMessages)
		// A wait that goes on through the new Session keeps its date.
		s.WaitingSince = clonePtr(cur.WaitingSince)
	} else {
		s.Rev = 1
		s.VoiceVocabulary = nil
		s.QueuedMessages = nil
		s.WaitingSince = nil
	}
	if s.ActiveSubagentIDs == nil {
		s.ActiveSubagentIDs = []string{}
	}
	m.tab.dateWait(&s, m.cfg.Now)
	m.routeAttentionLocked(&s)
	stored := cloneSession(&s)
	m.tab.sessions[s.ID] = &stored
	m.bus.publish(Event{Topic: sessionTopic(&s), Time: m.cfg.Now(), Frame: &koewire.SessionUpsert{Session: s}})
}

// removeSession forgets a session and publishes session.removed.
func (m *Manager) removeSession(id string) {
	id = ids.Norm(id)
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	cur := m.tab.sessions[id]
	if cur == nil {
		return
	}
	delete(m.tab.sessions, id)
	delete(m.tab.attention, id)
	m.bus.publish(Event{Topic: sessionTopic(cur), Time: m.cfg.Now(), Frame: &koewire.SessionRemoved{SessionID: id}})
}

// Session is the current Session of a saved session (a copy).
func (m *Manager) Session(id string) (koewire.Session, bool) {
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	s := m.tab.sessions[ids.Norm(id)]
	if s == nil {
		return koewire.Session{}, false
	}
	return cloneSession(s), true
}

// Sessions is every saved session's current Session, by sort order.
func (m *Manager) Sessions() []koewire.Session {
	out, _ := m.SessionWaits()
	return out
}

// SessionWaits is Sessions with the date each session that waits for the
// user (WaitOf) began waiting, by the manager's clock: its
// waiting_since (dateWait).
func (m *Manager) SessionWaits() (sessions []koewire.Session, since map[string]time.Time) {
	m.tab.mu.Lock()
	out := make([]koewire.Session, 0, len(m.tab.sessions))
	for _, s := range m.tab.sessions {
		out = append(out, cloneSession(s))
	}
	m.tab.mu.Unlock()
	since = map[string]time.Time{}
	for _, s := range out {
		if s.WaitingSince != nil {
			since[s.ID] = time.UnixMilli(*s.WaitingSince)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return out[i].ID < out[j].ID
	})
	return out, since
}

// ErrNoProjectName is CreateProject's error for a project without a name.
var ErrNoProjectName = errors.New("session: project without name")

// ErrProjectOrder is ReorderProjects' error for a list that does not name
// each project once.
var ErrProjectOrder = errors.New("session: the order does not name each project once")

// Projects is every project, with its revision, in the user's order.
func (m *Manager) Projects() []koewire.Project {
	saved := m.store.Projects()
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	for i, p := range saved {
		saved[i] = m.projectLocked(p, i)
	}
	return saved
}

// ReorderProjects puts the projects in the order of ids, each project once
// (ErrProjectOrder otherwise), and publishes project.upsert for each one
// whose place changed. It returns the projects in their new order.
func (m *Manager) ReorderProjects(ids []string) ([]koewire.Project, error) {
	moved, err := m.store.ReorderProjects(ids)
	if err != nil {
		return nil, err
	}
	for _, id := range moved {
		if _, err := m.publishProject(id); err != nil {
			return nil, err
		}
	}
	return m.Projects(), nil
}

// BusyReason is what a session is in the middle of, "" when it is idle: what
// stop_session and project.delete refuse on. It is the classifier's (WaitOf,
// StateName), with the subagents that still run when the main thread is at
// rest.
func BusyReason(s koewire.Session) string {
	switch w, _ := WaitOf(s); w {
	case WaitQuestion:
		return "waiting for the user to answer a question"
	case WaitPermission:
		return "waiting for the user to grant a permission"
	case WaitBlocked:
		// A block for a dialog of the agent waits in its terminal; any
		// other block is not something the session is in the middle of.
		if InDialog(s) {
			return "waiting for the user to answer a dialog in its terminal"
		}
	}
	switch classOf(s).State {
	case koewire.SessionStateCompacting:
		return "compacting its context"
	case koewire.SessionStateWorking:
		return "working on a turn"
	case koewire.SessionStateWaitingForBackground:
		if len(s.ActiveSubagentIDs) == 0 {
			return "running work in the background"
		}
	}
	if len(s.ActiveSubagentIDs) > 0 {
		return "running subagents"
	}
	return ""
}

// Project is the project with id.
func (m *Manager) Project(id string) (koewire.Project, bool) {
	p, index, ok := m.store.project(id)
	if !ok {
		return koewire.Project{}, false
	}
	m.tab.mu.Lock()
	defer m.tab.mu.Unlock()
	return m.projectLocked(p, index), true
}

func (m *Manager) projectLocked(p koewire.Project, index int) koewire.Project {
	out := p
	out.ID = ids.Norm(p.ID)
	if out.SortOrder == nil || *out.SortOrder <= 0 {
		out.SortOrder = new(int64(index + 1))
	}
	rev := m.tab.projRev[out.ID]
	if rev == 0 {
		rev = 1
		m.tab.projRev[out.ID] = rev
	}
	out.Rev = rev
	return out
}

// ProjectColors are the project color palette, in its order: a new project
// takes the first one no project uses.
var ProjectColors = []string{"blue", "purple", "pink", "red", "orange", "yellow", "green", "teal", "gray"}

// DefaultProjectIcon is the icon of a project that chose none, an SF Symbol:
// the first of the project icons' one source (assets/project-icons), the
// apps' ProjectIcon.default.
var DefaultProjectIcon = projecticons.Icons()[0].Symbol

// NextProjectColor is the color of a new project that names none, among
// projects: the first of ProjectColors no project uses, or one in turn when
// all are taken. The one place that decides it: NewProject puts it, and
// project.list says it beforehand.
func NextProjectColor(projects []koewire.Project) string {
	used := map[string]bool{}
	for _, p := range projects {
		used[p.Color] = true
	}
	for _, c := range ProjectColors {
		if !used[c] {
			return c
		}
	}
	return ProjectColors[len(projects)%len(ProjectColors)]
}

// NewProjectRequest describes a new project and its main session.
type NewProjectRequest struct {
	// ID is the new project's, when its client made it; empty is a new one.
	// A project that already has it is the one NewProject returns, with its
	// main session: the call was repeated.
	ID   string
	Name string
	// Root is the project's folder, absolute.
	Root string
	// Color and Icon: empty is the next free colour and the default icon.
	Color, Icon string
	// Agent and Model are the project's own (CheckProjectAgent), both ""
	// for none; the main session takes them as any session of it.
	Agent, Model string
	// MakeRoot creates Root when it is missing, once the rest is valid.
	MakeRoot bool
	// Main is its main session, as session.create's: Name (empty: the
	// project's), Cwd (empty: Root; relative to Root or absolute, and in
	// either case Root or a folder inside it), Agent,
	// Provider, Model, PermissionMode, InitialPrompt and Origin. ProjectID,
	// NoStart, Orchestrator and ResumeAgentSessionID are the project's own.
	Main CreateRequest
	// Start starts the main session's agent once both are saved.
	Start bool
}

// FolderError is a folder a new project cannot use: its root, or the
// working directory of its main session (missing, or outside the root:
// ErrOutsideRoot).
type FolderError struct {
	Path string
	Err  error
}

func (e *FolderError) Error() string { return fmt.Sprintf("folder %s: %v", e.Path, e.Err) }
func (e *FolderError) Unwrap() error { return e.Err }

// ErrOutsideRoot is a main session's folder that is not its project's root
// nor a folder inside it.
var ErrOutsideRoot = errors.New("not inside the project's folder")

// NewProject saves a new project with its main session. Every way of
// making a project (project.create, Koe's create_project, create_session in
// a new project) comes here, so no project is ever left for a client to
// complete. Nothing is saved, nor Root made, until all of it is valid: the
// project's name (CheckProjectName), its agent and model
// (CheckProjectAgent), the main session's name, folder (Root or a folder
// inside it) and agent, as Create checks them. A main session that names no
// agent takes the project's, as Create gives it, and when no agent can run
// now the default agent of sessions (savedDefaultAgent): the project is made all the same,
// and starting the session says what is missing. Then both are saved in one write
// (Store.PutProjectWithMain) and published, the session before the project
// that names it. A Root it made is removed again when that write fails.
// A start that fails (req.Start) leaves both saved: the error is returned
// with them, as Create returns its record.
func (m *Manager) NewProject(ctx context.Context, req NewProjectRequest) (koewire.Project, Record, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return koewire.Project{}, Record{}, ErrNoProjectName
	}
	if err := CheckProjectName(name); err != nil {
		return koewire.Project{}, Record{}, err
	}
	var def projectDefault
	var err error
	if def.agent, def.model, err = m.CheckProjectAgent(ctx, req.Agent, req.Model); err != nil {
		return koewire.Project{}, Record{}, err
	}
	root := filepath.Clean(req.Root)
	main := req.Main
	main.ProjectID, main.NoStart, main.Orchestrator, main.ResumeAgentSessionID = "", true, false, ""
	if strings.TrimSpace(main.Name) == "" {
		main.Name = name
	}
	switch {
	case strings.TrimSpace(main.Cwd) == "":
		main.Cwd = root
	case !filepath.IsAbs(main.Cwd):
		main.Cwd = filepath.Join(root, main.Cwd)
	}
	main.Cwd = filepath.Clean(main.Cwd)
	if !inside(root, main.Cwd) {
		return koewire.Project{}, Record{}, &FolderError{Path: main.Cwd, Err: ErrOutsideRoot}
	}
	if main.Cwd != root {
		// Another folder than the root must be there already: the engine
		// makes the root alone.
		if err := isDir(main.Cwd); err != nil {
			return koewire.Project{}, Record{}, &FolderError{Path: main.Cwd, Err: err}
		}
	}
	rec, err := m.mainRecord(ctx, main, def)
	if err != nil {
		return koewire.Project{}, Record{}, err
	}
	made := ""
	if req.MakeRoot {
		made = missingFrom(root)
		if err := os.MkdirAll(root, 0o755); err != nil { //nolint:gosec // a new project's folder, as any folder the user creates
			return koewire.Project{}, Record{}, &FolderError{Path: root, Err: err}
		}
	}
	if err := isDir(root); err != nil {
		return koewire.Project{}, Record{}, &FolderError{Path: root, Err: err}
	}
	color, icon := req.Color, req.Icon
	if color == "" {
		color = NextProjectColor(m.Projects())
	}
	if icon == "" {
		icon = DefaultProjectIcon
	}
	id, mainID := ids.Norm(req.ID), rec.ID()
	if id == "" {
		id = ids.UUID()
	}
	rec.Session.ProjectID = &id
	p := koewire.Project{ID: id, Name: name, Color: color, Icon: icon, RootDirectory: &root, MainSessionID: &mainID,
		Agent: koewire.OptString(def.agent), Model: koewire.OptString(def.model)}
	m.createMu.Lock()
	if have, ok := m.Project(id); ok {
		m.createMu.Unlock()
		if have.MainSessionID != nil {
			if main, ok := m.store.Session(*have.MainSessionID); ok {
				return have, main, nil
			}
		}
		return koewire.Project{}, Record{}, ErrNotFound
	}
	if err := m.store.PutProjectWithMain(p, rec); err != nil {
		m.createMu.Unlock()
		removeMade(root, made)
		return koewire.Project{}, Record{}, err
	}
	m.rememberSession(rec, def)
	rec, _ = m.store.Session(mainID)
	m.upsertSession(recordSession(rec, m.planNeedsOf(mainID)))
	p, err = m.publishProject(id)
	m.createMu.Unlock()
	if err != nil {
		return koewire.Project{}, Record{}, err
	}
	if !req.Start {
		return p, rec, nil
	}
	err = m.start(ctx, rec, false, main.InitialPrompt, main.Origin)
	if saved, ok := m.store.Session(mainID); ok {
		rec = saved
	}
	return p, rec, err
}

// inside tells whether dir is root or a folder inside it, by their clean
// paths.
func inside(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// missingFrom is the outermost folder of path that does not exist, which
// MkdirAll(path) makes; "" when path exists.
func missingFrom(path string) string {
	missing := ""
	for dir := path; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
			return missing
		}
		missing = dir
		if filepath.Dir(dir) == dir {
			return missing
		}
	}
}

// removeMade removes the folders MkdirAll made for root, from root up to
// made (missingFrom's), each only while empty; nothing when made is "".
func removeMade(root, made string) {
	if made == "" {
		return
	}
	for dir := root; ; dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil || dir == made || filepath.Dir(dir) == dir {
			return
		}
	}
}

// isDir is nil when path is an existing folder.
func isDir(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New("not a directory")
	}
	return nil
}

// ErrProjectName is a name no project may take: its main session carries
// it (project.update renames both), so a project takes only a name a
// session can take (CheckName).
var ErrProjectName = errors.New("session: that name cannot be a project's, whose main session carries it")

// CheckProjectName is nil when name can be a project's: ErrProjectName,
// wrapping CheckName's reason, when not.
func CheckProjectName(name string) error {
	if err := CheckName(name, false); err != nil {
		return fmt.Errorf("%w: %w", ErrProjectName, err)
	}
	return nil
}

// CreateProject saves a new project (a new id when p has none) and
// publishes project.upsert.
func (m *Manager) CreateProject(p koewire.Project) (koewire.Project, error) {
	if strings.TrimSpace(p.Name) == "" {
		return koewire.Project{}, ErrNoProjectName
	}
	if p.ID == "" {
		p.ID = ids.UUID()
	}
	p.ID = ids.Norm(p.ID)
	p.Rev = 0
	var created string
	err := m.store.Update(func(reg *Registry) error {
		var err error
		created, err = m.ensureMain(reg, &p)
		if err != nil {
			return err
		}
		reg.putProject(p)
		return nil
	})
	if err != nil {
		return koewire.Project{}, err
	}
	m.publishNewMain(created, projectDefaultOf(p))
	return m.publishProject(p.ID)
}

// UpdateProject changes a project with fn, saves it and publishes
// project.upsert with a higher rev; nothing when fn changed nothing.
// ErrNotFound for an unknown id; ErrProjectName, and nothing saved, for a
// new name its main session cannot take (CheckProjectName). Another agent
// or model of its own is told once it is saved (Config.ProjectAgentChanged).
func (m *Manager) UpdateProject(id string, fn func(*koewire.Project)) error {
	id = ids.Norm(id)
	changed := false
	var created string
	var was, now projectDefault
	err := m.store.Update(func(reg *Registry) error {
		for i := range reg.Projects {
			if !sameID(reg.Projects[i].ID, id) {
				continue
			}
			before := reg.Projects[i]
			p := jsonfile.Clone(before)
			fn(&p)
			p.ID, p.Rev = before.ID, 0
			if equalJSON(before, p) {
				return jsonfile.ErrUnchanged
			}
			if p.Name != before.Name {
				// Its main session takes the new name (project.update).
				if err := CheckProjectName(p.Name); err != nil {
					return err
				}
			}
			var err error
			created, err = m.ensureMain(reg, &p)
			if err != nil {
				return err
			}
			reg.Projects[i] = p
			changed = true
			was, now = projectDefaultOf(before), projectDefaultOf(p)
			return nil
		}
		return ErrNotFound
	})
	if err != nil || !changed {
		return err
	}
	m.publishNewMain(created, now)
	_, err = m.publishProject(id)
	if was != now && m.cfg.ProjectAgentChanged != nil {
		m.cfg.ProjectAgentChanged(id, was.agent)
	}
	return err
}

// DeleteProject removes a project (its sessions stay, without a project)
// and publishes project.removed and the sessions that changed.
func (m *Manager) DeleteProject(id string) error {
	id = ids.Norm(id)
	var saved string
	for _, p := range m.store.Projects() {
		if sameID(p.ID, id) {
			saved = p.ID
		}
	}
	if saved == "" {
		return ErrNotFound
	}
	if err := m.store.DeleteProject(saved); err != nil {
		return err
	}
	m.removeProjectImage(saved)
	m.tab.mu.Lock()
	delete(m.tab.projRev, id)
	m.bus.publish(Event{Topic: ProjectTopic(id), Time: m.cfg.Now(), Frame: &koewire.ProjectRemoved{ProjectID: id}})
	var orphans []string
	for sid, s := range m.tab.sessions {
		if s.ProjectID != nil && *s.ProjectID == id {
			orphans = append(orphans, sid)
		}
	}
	m.tab.mu.Unlock()
	for _, sid := range orphans {
		m.syncSaved(sid)
	}
	return nil
}

// publishProject raises the project's rev and publishes it whole.
func (m *Manager) publishProject(id string) (koewire.Project, error) {
	for i, p := range m.store.Projects() {
		if !sameID(p.ID, id) {
			continue
		}
		m.tab.mu.Lock()
		defer m.tab.mu.Unlock()
		out := p
		out.ID = ids.Norm(p.ID)
		if out.SortOrder == nil || *out.SortOrder <= 0 {
			out.SortOrder = new(int64(i + 1)) // as Projects
		}
		m.tab.projRev[out.ID]++
		out.Rev = m.tab.projRev[out.ID]
		m.bus.publish(Event{Topic: ProjectTopic(out.ID), Time: m.cfg.Now(), Frame: &koewire.ProjectUpsert{Project: out}})
		return out, nil
	}
	return koewire.Project{}, ErrNotFound
}

func equalJSON(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

func (m *Manager) mainRecord(ctx context.Context, main CreateRequest, def projectDefault) (Record, error) {
	kind, agent, err := m.createAgent(ctx, main, def, m.cfg.Log)
	if errors.Is(err, provider.ErrAgentNotInstalled) && strings.TrimSpace(main.Agent) == "" && main.Provider == "" {
		kind, agent, err = m.savedDefaultAgent(ctx, err)
	}
	if err != nil {
		return Record{}, err
	}
	main.Model = def.modelFor(main.Model, kind, agent)
	return m.newRecord(main, kind, agent)
}

func (m *Manager) publishNewMain(created string, def projectDefault) {
	if created != "" {
		if rec, ok := m.store.Session(created); ok {
			m.rememberSession(rec, def)
			m.upsertSession(recordSession(rec, planNeed{}))
		}
	}
}
