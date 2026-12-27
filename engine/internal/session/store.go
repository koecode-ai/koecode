// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package session is the engine's core: the persistent registry of projects and
// sessions, the session FSM, the KoeWire Session derived from it, each
// session's chat record, the event bus and the Manager that runs the sessions
// and reads their history. It speaks KoeWire only. Prompt provenance is
// internal/provenance.
package session

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/wire/koewire"
)

// RegistryFile is the registry's file name inside the state directory.
const RegistryFile = "sessions.json"

// RegistryLockFile, next to RegistryFile, is locked (flock) by whoever
// reads and rewrites the registry: `koecode serve` and every `koecode run`
// on the same data directory share the file.
const RegistryLockFile = "sessions.lock"

// registryVersion is the format of RegistryFile written by this engine.
const registryVersion = 2

// Registry is everything the store persists. Projects are
// saved without rev, which only lives in memory.
type Registry struct {
	Version  int               `json:"version"`
	Projects []koewire.Project `json:"projects"`
	Sessions []Record          `json:"sessions"`
}

// Record is one saved session: its Session without the live fields (they
// are rebuilt when it runs), plus what the engine needs to relaunch it.
type Record struct {
	// Session holds the saved fields: id, name, kind, project, paths, sort
	// order, task area, orchestrator, provider and its capabilities,
	// awaiting_reply_since, agent, the permission mode in force with
	// whether it is the session's own, Koe's footprint (footprint.go) and
	// the device its agent's terminal is open on (terminalopenon.go). The
	// rest is not saved (savedSessionKeys).
	Session koewire.Session `json:"session"`

	// ChosenViews is the view the user of each device last chose for the
	// session with the Chat and Terminal buttons, by device identity
	// (terminalopenon.go).
	ChosenViews map[string]koewire.SessionView `json:"chosen_views,omitempty"`

	// AgentSessionID is the agent's own session id (Claude Code's
	// --session-id / --resume), empty until the agent has one.
	AgentSessionID string `json:"agent_session_id,omitempty"`
	// PermissionMode the session is launched with; empty means the default.
	PermissionMode koewire.PermissionMode `json:"permission_mode,omitempty"`
	// SystemPrompt appended to the agent's own (--append-system-prompt).
	SystemPrompt string `json:"system_prompt,omitempty"`
	// Model is the agent's model (session.create.model); empty for the
	// provider's own choice.
	Model string `json:"model,omitempty"`
	// CreatedAt and UpdatedAt are kept for display and ordering.
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// LastActivityAt is when a prompt last reached the agent
	// (get_sessions_overview shows it); zero until the first one.
	LastActivityAt time.Time `json:"last_activity_at,omitzero"`
	// Open: its agent runs, or ran when the engine stopped; the next start
	// reopens it (ReopenSessions). A session the user closed, or whose agent
	// ended by itself, is not open.
	Open bool `json:"open,omitempty"`
	// KoeHandoff, on Koe only, is a change of Koe's agent whose new
	// conversation has not had its handoff yet (ChangeKoeAgent). It is
	// saved in the same write as the new agent and the cleared
	// conversation, so a restart finds Koe whole on one agent or the other.
	KoeHandoff *KoeAgentChange `json:"koe_handoff,omitempty"`
	// KoeHandoffExcerpt goes with KoeHandoff: the end of the conversation
	// Koe had before the change, read when it changed and bounded
	// (koeExcerptOf).
	KoeHandoffExcerpt *KoeExcerpt `json:"koe_handoff_excerpt,omitempty"`
	// PendingClear is a clear its agent asked for (RequestClear) that has
	// not run yet, or whose handoff has not gone yet (held.go).
	PendingClear *PendingClear `json:"pending_clear,omitempty"`
	// PendingContinuation: the continuation after a change of mode
	// (ContinuePrompt) is still to go, saved with the new mode.
	PendingContinuation bool `json:"pending_continuation,omitempty"`
	// HeldInFlight is the held item whose delivery began and is not
	// settled yet; found at start, it is reported and never typed again.
	HeldInFlight *HeldInFlight `json:"held_in_flight,omitempty"`
	// Block is the block the engine keeps for the session until its exit
	// rule, across restarts (block.go): a failed turn, the agent that
	// ended, a message not delivered, a denial of the automatic mode. A
	// new one replaces the one before.
	Block *Block `json:"block,omitempty"`
	// KoeFootprintCause is why Session.koe_footprint last changed
	// (footprint.go); empty when the session has no footprint.
	KoeFootprintCause FootprintCause `json:"koe_footprint_cause,omitempty"`
	// Attention is the route of the session's last attention event
	// (route.go), saved on every change of it so a restart keeps where an
	// event went and whether Koe settled it. It is read at start only for
	// the event whose key it names.
	Attention *SavedAttention `json:"attention,omitempty"`
}

// SavedAttention is an attention event's route as the registry keeps it.
type SavedAttention struct {
	// Key is the event's (AttentionEvent.Key).
	Key   string                `json:"key"`
	Route koewire.QuestionRoute `json:"route"`
	// At is when it got the route, unix ms.
	At      int64  `json:"at"`
	Reason  string `json:"reason,omitempty"`
	Settled bool   `json:"settled,omitempty"`
}

// ID is the saved session's id.
func (r Record) ID() string { return r.Session.ID }

// savedSessionKeys are the keys of a Session that the registry keeps;
// the others (rev, status, activity, turn, tool, subagents, permission,
// peer message, model, agent session id, web view) are live.
var savedSessionKeys = []string{
	"id", "name", "kind", "project_id", "path", "full_path", "sort_order",
	"task_area", "is_orchestrator", "provider", "provider_capabilities",
	"awaiting_reply_since", "agent", "permission_mode", "permission_mode_saved",
	"koe_footprint", "koe_footprint_at", "agent_terminal_open_on",
}

// MarshalJSON writes the record with only the saved keys of its Session.
func (r Record) MarshalJSON() ([]byte, error) {
	s, err := keepKeys(r.Session, savedSessionKeys)
	if err != nil {
		return nil, err
	}
	type plain Record
	return json.Marshal(struct {
		plain
		Session json.RawMessage `json:"session"`
	}{plain(r), s})
}

// MarshalJSON writes the projects without rev.
func (reg Registry) MarshalJSON() ([]byte, error) {
	projects := make([]json.RawMessage, len(reg.Projects))
	for i, p := range reg.Projects {
		b, err := dropKeys(p, "rev")
		if err != nil {
			return nil, err
		}
		projects[i] = b
	}
	sessions := reg.Sessions
	if sessions == nil {
		sessions = []Record{}
	}
	type plain Registry
	return json.Marshal(struct {
		plain
		Projects []json.RawMessage `json:"projects"`
		Sessions []Record          `json:"sessions"`
	}{plain(reg), projects, sessions})
}

// keepKeys is v as a JSON object with only keys.
func keepKeys(v any, keys []string) (json.RawMessage, error) {
	m, err := jsonFields(v)
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(keys))
	for _, k := range keys {
		if x, ok := m[k]; ok {
			out[k] = x
		}
	}
	return json.Marshal(out)
}

// dropKeys is v as a JSON object without keys.
func dropKeys(v any, keys ...string) (json.RawMessage, error) {
	m, err := jsonFields(v)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		delete(m, k)
	}
	return json.Marshal(m)
}

func jsonFields(v any) (map[string]json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	return m, json.Unmarshal(b, &m)
}

// ErrNotFound is returned for an unknown session or project id.
var ErrNotFound = errors.New("not found")

// ErrSessionExists is PutSession's error for an id already saved.
var ErrSessionExists = errors.New("session: the session is already saved")

// Store keeps the Registry in memory and writes it to disk atomically after
// every change. It is safe for concurrent use, also by several processes
// on one directory: each change holds RegistryLockFile and applies to the
// registry as it is on disk, so no process loses another's changes.
type Store struct {
	file *jsonfile.File[Registry]
	now  func() time.Time
}

// OpenStore loads the registry from dir (created with mode 0700 if missing).
// A file that cannot be parsed is renamed to sessions.corrupt-<date>.json
// and the store starts empty; the returned recovered path is then not empty. Sessions are loaded
// as not running: the live fields are not saved.
func OpenStore(dir string, now func() time.Time) (s *Store, recovered string, err error) {
	if now == nil {
		now = time.Now
	}
	f, recovered, err := jsonfile.Open(filepath.Join(dir, RegistryFile), jsonfile.Options[Registry]{
		LockPath: filepath.Join(dir, RegistryLockFile),
		Now:      now,
		Prepare:  func(reg *Registry) { reg.Version = registryVersion },
	})
	if err != nil {
		return nil, "", err
	}
	return &Store{file: f, now: now}, recovered, nil
}

// Path is the registry file.
func (s *Store) Path() string { return s.file.Path() }

// Snapshot returns a deep copy of the registry.
func (s *Store) Snapshot() Registry { return s.file.Snapshot() }

// Update applies fn to a copy of the registry as it is on disk (other
// processes may have changed it) and, when fn succeeds, saves it and makes
// it current, all under the registry's file lock. A failed save leaves the
// store unchanged.
func (s *Store) Update(fn func(*Registry) error) error {
	return s.file.Update(func(reg *Registry) error {
		if err := fn(reg); err != nil {
			return err
		}
		reg.Version = registryVersion
		return nil
	})
}

// Session returns the saved session with id.
func (s *Store) Session(id string) (rec Record, ok bool) {
	s.file.View(func(reg *Registry) {
		for _, r := range reg.Sessions {
			if sameID(r.ID(), id) {
				rec, ok = jsonfile.Clone(r), true
				return
			}
		}
	})
	return rec, ok
}

// Sessions returns every saved session ordered by SortOrder.
func (s *Store) Sessions() []Record {
	reg := s.Snapshot()
	sort.SliceStable(reg.Sessions, func(i, j int) bool {
		return reg.Sessions[i].Session.SortOrder < reg.Sessions[j].Session.SortOrder
	})
	return reg.Sessions
}

// PutSession saves r, a new session: one with the same id is
// ErrSessionExists (UpdateSession changes a saved session). Without a sort
// order it goes first. CreatedAt and UpdatedAt are set. Koe in another
// permission mode than KoePermissionMode is ErrKoePermissionMode.
func (s *Store) PutSession(r Record) error {
	if r.ID() == "" {
		return errors.New("session without id")
	}
	if err := koeModeRefused(r); err != nil {
		return err
	}
	return s.Update(func(reg *Registry) error {
		return reg.putSession(r, s.now().UTC())
	})
}

// putSession appends the new session r, saved at now (ErrSessionExists
// when its id is taken), first in the order unless it brings its place.
func (reg *Registry) putSession(r Record, now time.Time) error {
	r.UpdatedAt = now
	for _, o := range reg.Sessions {
		if sameID(o.ID(), r.ID()) {
			return ErrSessionExists
		}
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	if r.Session.SortOrder == 0 {
		// Stay below zero even after a client renumbers from zero.
		var first int64
		for _, o := range reg.Sessions {
			first = min(first, o.Session.SortOrder)
		}
		r.Session.SortOrder = first - 1
	}
	reg.Sessions = append(reg.Sessions, r)
	return nil
}

// PutProjectWithMain saves the new project p and its main session r in one
// write, under the registry's lock: both or neither, so no project is ever
// saved without its main session nor a main session without its project.
func (s *Store) PutProjectWithMain(p koewire.Project, r Record) error {
	p.Rev = 0
	if p.ID == "" || r.ID() == "" {
		return errors.New("project or main session without id")
	}
	if p.MainSessionID == nil || !sameID(*p.MainSessionID, r.ID()) {
		return errors.New("the session is not the project's main one")
	}
	return s.Update(func(reg *Registry) error {
		for _, o := range reg.Projects {
			if sameID(o.ID, p.ID) {
				return errors.New("project exists")
			}
		}
		if err := reg.putSession(r, s.now().UTC()); err != nil {
			return err
		}
		reg.putProject(p)
		return nil
	})
}

// UpdateSession applies fn to the saved session with id, all under the
// registry's lock, and saves it when fn returns true (UpdatedAt is set).
// It reports whether it saved; ErrNotFound for an unknown id, and
// ErrKoePermissionMode (nothing saved) when fn changes Koe's permission
// mode to another than KoePermissionMode.
// A Manager changes its sessions through Manager.UpdateSaved, which also
// brings their Session in step.
func (s *Store) UpdateSession(id string, fn func(*Record) bool) (bool, error) {
	changed := false
	err := s.Update(func(reg *Registry) error {
		for i := range reg.Sessions {
			if sameID(reg.Sessions[i].ID(), id) {
				project := reg.Sessions[i].Session.ProjectID
				before := reg.Sessions[i].PermissionMode
				if !fn(&reg.Sessions[i]) {
					return jsonfile.ErrUnchanged
				}
				if next := reg.Sessions[i].Session.ProjectID; project != nil && (next == nil || !sameID(*next, *project)) && reg.isMain(id) {
					return ErrMainSession
				}
				if reg.Sessions[i].PermissionMode != before {
					if err := koeModeRefused(reg.Sessions[i]); err != nil {
						// Koe's permission mode is fixed: nothing saves another.
						return err
					}
				}
				reg.Sessions[i].UpdatedAt = s.now().UTC()
				changed = true
				return nil
			}
		}
		return ErrNotFound
	})
	return changed && err == nil, err
}

// SaveAttention saves a as the route of session id's attention event,
// leaving UpdatedAt as it is: a route is no change of the session's own.
// Nothing is written when a is the one saved; ErrNotFound for an unknown
// id.
func (s *Store) SaveAttention(id string, a SavedAttention) error {
	return s.Update(func(reg *Registry) error {
		for i := range reg.Sessions {
			if sameID(reg.Sessions[i].ID(), id) {
				if cur := reg.Sessions[i].Attention; cur != nil && *cur == a {
					return jsonfile.ErrUnchanged
				}
				reg.Sessions[i].Attention = &a
				return nil
			}
		}
		return ErrNotFound
	})
}

// DeleteSession removes the session with id.
func (s *Store) DeleteSession(id string) error {
	return s.Update(func(reg *Registry) error {
		if reg.isMain(id) {
			return ErrMainSession
		}
		for i := range reg.Sessions {
			if sameID(reg.Sessions[i].ID(), id) {
				reg.Sessions = append(reg.Sessions[:i], reg.Sessions[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
}

// Projects returns every project.
func (s *Store) Projects() (projects []koewire.Project) {
	s.file.View(func(reg *Registry) {
		if len(reg.Projects) == 0 {
			projects = []koewire.Project{}
			return
		}
		projects = jsonfile.Clone(reg.Projects)
	})
	return projects
}

// project copies only the requested project and returns its position for
// registries saved before projects had an explicit sort order.
func (s *Store) project(id string) (p koewire.Project, index int, ok bool) {
	id = ids.Norm(id)
	s.file.View(func(reg *Registry) {
		for i, saved := range reg.Projects {
			if ids.Norm(saved.ID) == id {
				p, index, ok = jsonfile.Clone(saved), i, true
				return
			}
		}
	})
	return p, index, ok
}

// PutProject inserts p, or replaces the project with the same id.
func (s *Store) PutProject(p koewire.Project) error {
	p.Rev = 0
	if p.ID == "" {
		return errors.New("project without id")
	}
	return s.Update(func(reg *Registry) error {
		reg.putProject(p)
		return nil
	})
}

// putProject inserts p last in the user's order, or replaces the project
// with the same id where it is (p keeps that project's place unless it
// brings its own).
func (reg *Registry) putProject(p koewire.Project) {
	reg.numberProjects()
	for i := range reg.Projects {
		if sameID(reg.Projects[i].ID, p.ID) {
			if p.SortOrder == nil {
				p.SortOrder = reg.Projects[i].SortOrder
			}
			reg.Projects[i] = p
			return
		}
	}
	last := int64(0)
	for _, o := range reg.Projects {
		last = max(last, *o.SortOrder)
	}
	p.SortOrder = new(last + 1)
	reg.Projects = append(reg.Projects, p)
}

// numberProjects gives each project without a place its position in the
// list (files written before project.reorder have none), so that a delete
// does not renumber the rest and a new project never ties with a number a
// client already holds.
func (reg *Registry) numberProjects() {
	for i := range reg.Projects {
		if reg.Projects[i].SortOrder == nil || *reg.Projects[i].SortOrder <= 0 {
			reg.Projects[i].SortOrder = new(int64(i + 1))
		}
	}
}

// ReorderProjects puts the projects in the order of order, which must name
// each of them once (ErrProjectOrder otherwise), numbering them from 1. It
// returns the ids whose place changed.
func (s *Store) ReorderProjects(order []string) ([]string, error) {
	var moved []string
	err := s.Update(func(reg *Registry) error {
		if len(order) != len(reg.Projects) {
			return ErrProjectOrder
		}
		reg.numberProjects()
		byID := make(map[string]koewire.Project, len(reg.Projects))
		for _, p := range reg.Projects {
			byID[ids.Norm(p.ID)] = p
		}
		out := make([]koewire.Project, 0, len(order))
		for i, id := range order {
			p, ok := byID[ids.Norm(id)]
			if !ok {
				return ErrProjectOrder // unknown or repeated
			}
			delete(byID, ids.Norm(id))
			if *p.SortOrder != int64(i+1) {
				moved = append(moved, ids.Norm(p.ID))
			}
			p.SortOrder = new(int64(i + 1))
			out = append(out, p)
		}
		reg.Projects = out
		return nil
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// DeleteProject removes the project with id; its sessions stay, without a
// project.
func (s *Store) DeleteProject(id string) error {
	return s.Update(func(reg *Registry) error {
		reg.numberProjects()
		for i := range reg.Projects {
			if sameID(reg.Projects[i].ID, id) {
				reg.Projects = append(reg.Projects[:i], reg.Projects[i+1:]...)
				for j := range reg.Sessions {
					if p := reg.Sessions[j].Session.ProjectID; p != nil && sameID(*p, id) {
						reg.Sessions[j].Session.ProjectID = nil
					}
				}
				return nil
			}
		}
		return ErrNotFound
	})
}
