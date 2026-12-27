// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package tasks is the engine's project task board:
// one ordered list per scope (a project, or a session without one), each kept
// in its own JSON file under <data>/tasks/. Register serves it as the KoeWire
// methods task.*; every change is published on the bus as task.upsert,
// task.removed or task.reordered.
package tasks

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// DirName is the store's folder in the engine's data directory.
const DirName = "tasks"

// sessionPrefix marks the file of a session's scope (session-<id>.json); a
// project's is <id>.json.
const sessionPrefix = "session-"

// Errors of the store; Register answers them with their rpc codes.
var (
	// ErrNotFound: no such task (in the scope given, or in any).
	ErrNotFound = errors.New("tasks: task not found")
	// ErrEmptyTitle: a task needs a title.
	ErrEmptyTitle = errors.New("tasks: empty title")
	// ErrBadScope: the scope is not project or session, or its id is not a
	// UUID.
	ErrBadScope = errors.New("tasks: invalid scope")
	// ErrBothFilters: List takes an area or a view area, not both.
	ErrBothFilters = errors.New("tasks: an area and a view area are exclusive")
	// ErrBadValue: a status or priority this engine does not know.
	ErrBadValue = errors.New("tasks: unknown value")
)

// Scope is the owner of a list: a project, or a session without one.
type Scope struct {
	Kind koewire.TaskScope
	// ID is the project's or the session's id, in lower case.
	ID string
}

// ProjectScope and SessionScope make scopes.
func ProjectScope(id string) Scope { return Scope{Kind: koewire.TaskScopeProject, ID: ids.Norm(id)} }

// SessionScope is the scope of a session without a project.
func SessionScope(id string) Scope { return Scope{Kind: koewire.TaskScopeSession, ID: ids.Norm(id)} }

// ScopeOf is the scope of a session's tasks: its project's, or its own when
// it has none.
func ScopeOf(s koewire.Session) Scope {
	if s.ProjectID != nil && *s.ProjectID != "" {
		return ProjectScope(*s.ProjectID)
	}
	return SessionScope(s.ID)
}

func (sc Scope) String() string { return string(sc.Kind) + "/" + sc.ID }

// valid checks the kind and the id (a UUID) and lowers the id.
func (sc Scope) valid() (Scope, error) {
	sc.ID = ids.Norm(sc.ID)
	if !sc.Kind.Known() || !ids.IsUUID(sc.ID) {
		return sc, fmt.Errorf("%w: %s %q", ErrBadScope, sc.Kind, sc.ID)
	}
	return sc, nil
}

// fileName is the scope's file in the store's folder.
func (sc Scope) fileName() string {
	if sc.Kind == koewire.TaskScopeSession {
		return sessionPrefix + sc.ID + ".json"
	}
	return sc.ID + ".json"
}

// scopeOfFile is the scope a file of the folder holds; false for any other
// file (a *.corrupt-*.json set aside, a temporary file).
func scopeOfFile(name string) (Scope, bool) {
	stem, ok := strings.CutSuffix(name, ".json")
	if !ok {
		return Scope{}, false
	}
	sc := Scope{Kind: koewire.TaskScopeProject, ID: stem}
	if rest, ok := strings.CutPrefix(stem, sessionPrefix); ok {
		sc = Scope{Kind: koewire.TaskScopeSession, ID: rest}
	}
	sc, err := sc.valid()
	return sc, err == nil
}

// fileFormat is what a scope's file holds: its tasks in their order.
type fileFormat struct {
	Version int            `json:"version"`
	Tasks   []koewire.Task `json:"tasks"`
}

const fileVersion = 1

// Config configures Open.
type Config struct {
	// Dir is the store's folder (<data>/tasks).
	Dir string
	// Publisher gets the events of every change (none when nil).
	Publisher session.Publisher
	// Sessions are the engine's sessions, for the areas they declare
	// (task_area); none when nil.
	Sessions func() []koewire.Session
	// Log gets the files set aside (discarded when nil).
	Log *slog.Logger
	// Now and NewID replace the clock and the task ids in tests.
	Now   func() time.Time
	NewID func() string
}

// Store holds the task lists of every scope. It is safe for concurrent use;
// its changes apply, and their events are published, in the order they
// arrive.
type Store struct {
	cfg Config

	mu     sync.Mutex
	scopes map[Scope]*jsonfile.File[fileFormat]
}

// Open loads every list in cfg.Dir (creating it when missing). A file that
// cannot be read is set aside as <name>.corrupt-<stamp>.json, as jsonfile
// does, and its scope starts empty: it is never overwritten.
func Open(cfg Config) (*Store, error) {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = ids.UUID
	}
	if cfg.Sessions == nil {
		cfg.Sessions = func() []koewire.Session { return nil }
	}
	s := &Store{cfg: cfg, scopes: map[Scope]*jsonfile.File[fileFormat]{}}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(cfg.Dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		sc, ok := scopeOfFile(e.Name())
		if !ok || e.IsDir() {
			continue
		}
		if _, err := s.fileLocked(sc); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// fileLocked is the scope's file, opened on first use. s.mu is held.
func (s *Store) fileLocked(sc Scope) (*jsonfile.File[fileFormat], error) {
	if f := s.scopes[sc]; f != nil {
		return f, nil
	}
	f, recovered, err := jsonfile.Open(filepath.Join(s.cfg.Dir, sc.fileName()), jsonfile.Options[fileFormat]{Now: s.cfg.Now})
	if err != nil {
		return nil, err
	}
	if recovered != "" {
		s.cfg.Log.Warn("task file unreadable, moved aside", "scope", sc.String(), "path", recovered)
	}
	s.scopes[sc] = f
	return f, nil
}

// tasksLocked is a copy of the scope's list (empty for a scope with no
// file yet, which is not created).
func (s *Store) tasksLocked(sc Scope) []koewire.Task {
	f := s.scopes[sc]
	if f == nil {
		return nil
	}
	list := f.Snapshot().Tasks
	for i := range list {
		list[i].Status = liveStatus(list[i].Status)
	}
	return list
}

// liveStatus is the status st stands for: a finished task is done. Files and
// clients from when the user verified by hand what an agent finished have
// verified for some; they are read and taken as done, and a file is not
// written again for it.
func liveStatus(st koewire.TaskStatus) koewire.TaskStatus {
	if st == koewire.TaskStatusVerified {
		return koewire.TaskStatusDone
	}
	return st
}

// saveLocked replaces the scope's list.
func (s *Store) saveLocked(sc Scope, list []koewire.Task) error {
	f, err := s.fileLocked(sc)
	if err != nil {
		return err
	}
	return f.Update(func(v *fileFormat) error {
		v.Version = fileVersion
		v.Tasks = list
		return nil
	})
}

// Scopes is every scope with a list, in no particular order.
func (s *Store) Scopes() []Scope {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Scope, 0, len(s.scopes))
	for sc := range s.scopes {
		out = append(out, sc)
	}
	return out
}

// Filter narrows List.
type Filter struct {
	// Area, when set, keeps only the tasks of that area (case-insensitive;
	// blank keeps only the general ones).
	Area *string
	// ViewArea, when set, keeps what a session of that area shows: its tasks and
	// the general ones (blank: every task).
	ViewArea *string
	// Status, when set, keeps only the tasks with it.
	Status *koewire.TaskStatus
}

// List is the scope's tasks in their stored order, filtered, and every
// area the scope knows (of its tasks and of its sessions' task_area), one
// spelling each, sorted.
func (s *Store) List(sc Scope, f Filter) (tasks []koewire.Task, areas []string, err error) {
	all, areas, err := s.read(sc, f)
	if err != nil {
		return nil, nil, err
	}
	return filtered(all, f), areas, nil
}

// read is every task of the scope and its areas, once f is checked.
func (s *Store) read(sc Scope, f Filter) (all []koewire.Task, areas []string, err error) {
	if sc, err = sc.valid(); err != nil {
		return nil, nil, err
	}
	if f.Area != nil && f.ViewArea != nil {
		return nil, nil, ErrBothFilters
	}
	s.mu.Lock()
	all = s.tasksLocked(sc)
	s.mu.Unlock()
	return all, s.areas(sc, all), nil
}

// filtered is the tasks of all that f keeps.
func filtered(all []koewire.Task, f Filter) []koewire.Task {
	out := []koewire.Task{}
	for _, t := range all {
		switch {
		case f.Area != nil && !sameArea(t.Area, f.Area):
		case f.ViewArea != nil && !viewIncludes(f.ViewArea, t.Area):
		case f.Status != nil && t.Status != liveStatus(*f.Status):
		default:
			out = append(out, t)
		}
	}
	return out
}

// NewTask is what Create takes.
type NewTask struct {
	// ID is the new task's, when its client made it; empty is a new one.
	ID       string
	Title    string
	Priority koewire.TaskPriority // none when empty
	Notes    *string
	Area     *string
}

// Create adds a pending task at the end of the scope's list and publishes
// task.upsert. A task of the list that already has in.ID is the one it
// returns: the call was repeated.
func (s *Store) Create(sc Scope, in NewTask) (koewire.Task, error) {
	sc, err := sc.valid()
	if err != nil {
		return koewire.Task{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return koewire.Task{}, ErrEmptyTitle
	}
	prio := in.Priority
	if prio == "" {
		prio = koewire.TaskPriorityNone
	}
	if !prio.Known() {
		return koewire.Task{}, fmt.Errorf("%w: priority %q", ErrBadValue, prio)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.tasksLocked(sc)
	id := ids.Norm(in.ID)
	if id == "" {
		id = ids.Norm(s.cfg.NewID())
	} else if where, ok := s.findLocked(id, &sc); ok {
		if where != sc {
			return koewire.Task{}, ids.ErrTaken
		}
		return list[slices.IndexFunc(list, func(t koewire.Task) bool { return t.ID == id })], nil
	}
	t := koewire.Task{
		ID:        id,
		Title:     title,
		Status:    koewire.TaskStatusPending,
		Priority:  prio,
		CreatedAt: s.cfg.Now().UnixMilli(),
		Notes:     trimmedText(in.Notes),
		Area:      s.canonicalArea(sc, list, in.Area),
	}
	if textCost(t) > MaxTaskText {
		return koewire.Task{}, ErrTooLong
	}
	list = append(list, t)
	if err := s.saveLocked(sc, list); err != nil {
		return koewire.Task{}, err
	}
	s.publishUpsert(sc, list, t)
	return t, nil
}

// Change is what Update changes; nil fields keep their value.
type Change struct {
	Title    *string
	Status   *koewire.TaskStatus
	Priority *koewire.TaskPriority
	// Notes and Resolution are trimmed; blank removes them.
	Notes      *string
	Resolution *string
	// NotesEdits and ResolutionEdits change part of the stored text instead
	// of Notes or Resolution (never both for one): made in order under the
	// store's lock on the text as stored, all or nothing (textedit.Resolve),
	// up to MaxEditedText bytes.
	NotesEdits      []textedit.Edit
	ResolutionEdits []textedit.Edit
	// Area is canonicalized as in Create; blank makes the task general.
	Area *string
}

// Update changes a task and publishes task.upsert (nothing when the change
// leaves it as it was). The task is looked for in sc first, when given, then
// in every scope (task ids are unique). A new status sets the dates.
func (s *Store) Update(sc *Scope, id string, ch Change) (Scope, koewire.Task, error) {
	if sc != nil {
		v, err := sc.valid()
		if err != nil {
			return Scope{}, koewire.Task{}, err
		}
		sc = &v
	}
	if ch.Status != nil && !ch.Status.Known() {
		return Scope{}, koewire.Task{}, fmt.Errorf("%w: status %q", ErrBadValue, *ch.Status)
	}
	if ch.Priority != nil && !ch.Priority.Known() {
		return Scope{}, koewire.Task{}, fmt.Errorf("%w: priority %q", ErrBadValue, *ch.Priority)
	}
	var title string
	if ch.Title != nil {
		if title = strings.TrimSpace(*ch.Title); title == "" {
			return Scope{}, koewire.Task{}, ErrEmptyTitle
		}
	}
	id = ids.Norm(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	where, ok := s.findLocked(id, sc)
	if !ok {
		return Scope{}, koewire.Task{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	list := s.tasksLocked(where)
	i := slices.IndexFunc(list, func(t koewire.Task) bool { return t.ID == id })
	before := list[i]
	t := jsonfile.Clone(before)
	if ch.Title != nil {
		t.Title = title
	}
	if ch.Priority != nil {
		t.Priority = *ch.Priority
	}
	notes, err := textedit.Resolve(ch.Notes, ch.NotesEdits, text(t.Notes), MaxEditedText)
	if err != nil {
		return Scope{}, koewire.Task{}, err
	}
	resolution, err := textedit.Resolve(ch.Resolution, ch.ResolutionEdits, text(t.Resolution), MaxEditedText)
	if err != nil {
		return Scope{}, koewire.Task{}, err
	}
	if notes != nil {
		t.Notes = trimmedText(notes)
	}
	if resolution != nil {
		t.Resolution = trimmedText(resolution)
	}
	if ch.Area != nil {
		t.Area = s.canonicalArea(where, list, ch.Area)
	}
	if ch.Status != nil && liveStatus(*ch.Status) != t.Status {
		s.applyStatus(&t, liveStatus(*ch.Status))
	}
	if equalTask(before, t) {
		return where, framed(t), nil
	}
	// One stored before the limit keeps its texts, and may only be shortened.
	if c := textCost(t); c > MaxTaskText && c > textCost(before) {
		return Scope{}, koewire.Task{}, ErrTooLong
	}
	list[i] = t
	if err := s.saveLocked(where, list); err != nil {
		return Scope{}, koewire.Task{}, err
	}
	s.publishUpsert(where, list, t)
	if finished(before) && !finished(t) {
		// It is back among the open tasks, in the place it had.
		s.publishOrder(where, list)
	}
	return where, framed(t), nil
}

// applyStatus sets the status and its dates: done sets when it was
// completed; pending and in_progress drop it, with the date an engine from
// before put when the user verified the task.
func (s *Store) applyStatus(t *koewire.Task, st koewire.TaskStatus) {
	t.Status = st
	if st != koewire.TaskStatusDone {
		t.CompletedAt, t.VerifiedAt = nil, nil
		return
	}
	if t.CompletedAt == nil {
		now := s.cfg.Now().UnixMilli()
		t.CompletedAt = &now
	}
}

// Delete removes the tasks of one scope and publishes task.removed. With
// sc nil the scope is that of the first id that exists. Ids not in the
// scope are ignored; ErrNotFound when none is. It returns the scope and the
// ids deleted.
func (s *Store) Delete(sc *Scope, taskIDs []string) (Scope, []string, error) {
	if sc != nil {
		v, err := sc.valid()
		if err != nil {
			return Scope{}, nil, err
		}
		sc = &v
	}
	wanted := make([]string, len(taskIDs))
	for i, id := range taskIDs {
		wanted[i] = ids.Norm(id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var where Scope
	if sc != nil {
		where = *sc
	} else {
		found := false
		for _, id := range wanted {
			if where, found = s.findLocked(id, nil); found {
				break
			}
		}
		if !found {
			return Scope{}, nil, fmt.Errorf("%w: %s", ErrNotFound, strings.Join(wanted, ", "))
		}
	}
	list := s.tasksLocked(where)
	kept := make([]koewire.Task, 0, len(list))
	removed := []string{}
	for _, t := range list {
		if slices.Contains(wanted, t.ID) {
			removed = append(removed, t.ID)
		} else {
			kept = append(kept, t)
		}
	}
	if len(removed) == 0 {
		return Scope{}, nil, fmt.Errorf("%w: %s", ErrNotFound, strings.Join(wanted, ", "))
	}
	if err := s.saveLocked(where, kept); err != nil {
		return Scope{}, nil, err
	}
	s.publish(where, &koewire.TaskRemoved{Scope: where.Kind, ScopeID: where.ID, TaskIDs: removed, Finished: finishedByArea(kept)})
	return where, removed, nil
}

// Reorder puts these pending tasks of the scope in this order, in the places
// they already hold; every other task keeps its place. When an id is not a
// pending task of the scope, or repeats, nothing changes and it reports
// false. A change publishes task.reordered.
func (s *Store) Reorder(sc Scope, taskIDs []string) (bool, error) {
	sc, err := sc.valid()
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.tasksLocked(sc)
	pending := map[string]koewire.Task{}
	for _, t := range list {
		if t.Status == koewire.TaskStatusPending {
			pending[t.ID] = t
		}
	}
	ordered := make([]koewire.Task, 0, len(taskIDs))
	seen := map[string]bool{}
	for _, id := range taskIDs {
		id = ids.Norm(id)
		t, ok := pending[id]
		if !ok || seen[id] {
			return false, nil
		}
		seen[id] = true
		ordered = append(ordered, t)
	}
	out := slices.Clone(list)
	next := 0
	for i, t := range list {
		if seen[t.ID] {
			out[i] = ordered[next]
			next++
		}
	}
	if slices.EqualFunc(out, list, func(a, b koewire.Task) bool { return a.ID == b.ID }) {
		return true, nil
	}
	if err := s.saveLocked(sc, out); err != nil {
		return false, err
	}
	s.publishOrder(sc, out)
	return true, nil
}

// findLocked looks for the task in prefer, when given, and else in every
// scope (in a stable order, so the answer does not change between calls).
func (s *Store) findLocked(id string, prefer *Scope) (Scope, bool) {
	has := func(sc Scope) bool {
		f := s.scopes[sc]
		if f == nil {
			return false
		}
		found := false
		f.View(func(v *fileFormat) {
			found = slices.ContainsFunc(v.Tasks, func(t koewire.Task) bool { return t.ID == id })
		})
		return found
	}
	if prefer != nil && has(*prefer) {
		return *prefer, true
	}
	all := make([]Scope, 0, len(s.scopes))
	for sc := range s.scopes {
		all = append(all, sc)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].String() < all[j].String() })
	for _, sc := range all {
		if has(sc) {
			return sc, true
		}
	}
	return Scope{}, false
}

// sessionAreas are the task_area of the scope's sessions.
func (s *Store) sessionAreas(sc Scope) []string {
	var out []string
	for _, ses := range s.cfg.Sessions() {
		if ScopeOf(ses) != sc {
			continue
		}
		if a := normalizedArea(ses.TaskArea); a != nil {
			out = append(out, *a)
		}
	}
	return out
}

// canonicalArea is the spelling the area already has in the scope, on a
// task or as a session's default, so "Web" and " web " stay one area; nil
// for a blank one (general).
func (s *Store) canonicalArea(sc Scope, list []koewire.Task, raw *string) *string {
	a := normalizedArea(raw)
	if a == nil {
		return nil
	}
	for _, t := range list {
		if t.Area != nil && strings.EqualFold(*t.Area, *a) {
			v := *t.Area
			return &v
		}
	}
	for _, known := range s.sessionAreas(sc) {
		if strings.EqualFold(known, *a) {
			return &known
		}
	}
	return a
}

// areas is every area of the scope, one spelling each (the one
// canonicalArea picks), sorted ignoring case.
func (s *Store) areas(sc Scope, list []koewire.Task) []string {
	known := []string{}
	for _, t := range list {
		if t.Area != nil {
			known = append(known, *t.Area)
		}
	}
	known = append(known, s.sessionAreas(sc)...)
	out := []string{}
	for _, a := range known {
		if !slices.ContainsFunc(out, func(b string) bool { return strings.EqualFold(a, b) }) {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		li, lj := strings.ToLower(out[i]), strings.ToLower(out[j])
		if li != lj {
			return li < lj
		}
		return out[i] < out[j]
	})
	return out
}

// publishUpsert tells that t, of the scope's list, is new or changed.
func (s *Store) publishUpsert(sc Scope, list []koewire.Task, t koewire.Task) {
	s.publish(sc, &koewire.TaskUpsert{Scope: sc.Kind, ScopeID: sc.ID, Task: framed(t), Finished: finishedByArea(list)})
}

// publishOrder tells the order of the open tasks of the scope's list.
func (s *Store) publishOrder(sc Scope, list []koewire.Task) {
	s.publish(sc, &koewire.TaskReordered{Scope: sc.Kind, ScopeID: sc.ID, TaskIDs: openIDs(list)})
}

// publish sends ev with the scope's topic: the project's, or the session's
// for a session without one.
func (s *Store) publish(sc Scope, ev koewire.Message) {
	if s.cfg.Publisher == nil {
		return
	}
	t := session.ProjectTopic(sc.ID)
	if sc.Kind == koewire.TaskScopeSession {
		t = session.SessionTopic(sc.ID)
	}
	s.cfg.Publisher.Publish(session.Event{Topic: t, Frame: ev, Time: s.cfg.Now()})
}

// normalizedArea is the trimmed area, nil when blank (TaskItem.normalizedArea).
func normalizedArea(raw *string) *string {
	if raw == nil {
		return nil
	}
	a := strings.TrimSpace(*raw)
	if a == "" {
		return nil
	}
	return &a
}

// sameArea compares two areas ignoring case; two general ones are the same
// (TaskItem.sameArea).
func sameArea(a, b *string) bool {
	x, y := normalizedArea(a), normalizedArea(b)
	if x == nil || y == nil {
		return x == nil && y == nil
	}
	return strings.EqualFold(*x, *y)
}

// viewIncludes is TaskAreaFilter.includes: a view with no area shows every
// task, and any view shows the general ones.
func viewIncludes(view, area *string) bool {
	if normalizedArea(view) == nil || normalizedArea(area) == nil {
		return true
	}
	return sameArea(view, area)
}

// MaxEditedText is the most bytes a task's notes or resolution may have
// after their edits: the most a whole write can carry, since it reaches the
// engine in one KoeWire frame.
const MaxEditedText = koewire.MaxFrameBytes

// text is an optional text, "" when absent.
func text(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// trimmedText is notes or resolution as stored: trimmed, nil when blank.
func trimmedText(raw *string) *string {
	if raw == nil {
		return nil
	}
	v := strings.TrimSpace(*raw)
	if v == "" {
		return nil
	}
	return &v
}

func equalTask(a, b koewire.Task) bool {
	eqI := func(x, y *int64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	eqS := func(x, y *string) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.ID == b.ID && a.Title == b.Title && a.Status == b.Status && a.Priority == b.Priority &&
		a.CreatedAt == b.CreatedAt && eqI(a.CompletedAt, b.CompletedAt) && eqI(a.VerifiedAt, b.VerifiedAt) &&
		eqS(a.Notes, b.Notes) && eqS(a.Resolution, b.Resolution) && eqS(a.Area, b.Area)
}
