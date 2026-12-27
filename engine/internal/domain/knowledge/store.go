// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package knowledge is the engine's knowledge base: curated procedures and notes, global or per
// project. Each scope is a Claude Code plugin folder under
// <data>/knowledge/ (global/ and projects/<id>/), passed to the sessions
// with --plugin-dir: procedures live in skills/<slug>/SKILL.md, so the CLI
// serves them as skills; notes in notes/<slug>/NOTE.md, which it ignores. The
// metadata sits next to each in entry.json.
package knowledge

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// DirName is the store's folder in the engine's data directory.
const DirName = "knowledge"

// Errors of the store. The messages of the ones a client can cause are also
// what the MCP tool shows.
var (
	// ErrNotFound: no such entry, or no such project.
	ErrNotFound = errors.New("knowledge: not found")
	// ErrBadScope: the scope is not global or project, or the project id is
	// missing or not a UUID.
	ErrBadScope = errors.New("knowledge: invalid scope")
	// ErrBadKind: a kind other than procedure or note.
	ErrBadKind = errors.New("knowledge: invalid kind")
	// ErrTitleRequired and the next three: a field an entry needs.
	ErrTitleRequired   = errors.New("`title` is required")
	ErrSummaryRequired = errors.New("`description` is required: one line saying when to use the entry")
	ErrBodyRequired    = errors.New("`body` is required when creating an entry")
	ErrKindRequired    = errors.New("`kind` is required when creating an entry: \"procedure\" (how to do something, served as a skill) or \"note\" (information)")
	// ErrInvalidSlug: the slug asked for has no letter or digit.
	ErrInvalidSlug = errors.New("knowledge: invalid slug")
	// ErrSlugTaken: another entry of the scope has the slug asked for.
	ErrSlugTaken = errors.New("knowledge: slug taken")
)

// textError is an error with its own message that is (errors.Is) one of the
// sentinels above.
type textError struct {
	kind error
	msg  string
}

func (e *textError) Error() string { return e.msg }
func (e *textError) Unwrap() error { return e.kind }

func notFound(ref string) error {
	return &textError{kind: ErrNotFound, msg: fmt.Sprintf("knowledge entry '%s' not found", ref)}
}

func projectNotFound(id string) error {
	return &textError{kind: ErrNotFound, msg: fmt.Sprintf("project '%s' not found", id)}
}

// Scope is where an entry lives: global, or a project.
type Scope struct {
	Kind koewire.KnowledgeScope
	// ProjectID is the project's id in lower case ("" for global).
	ProjectID string
}

// Global is the global scope.
func Global() Scope { return Scope{Kind: koewire.KnowledgeScopeGlobal} }

// Project is a project's scope.
func Project(id string) Scope {
	return Scope{Kind: koewire.KnowledgeScopeProject, ProjectID: ids.Norm(id)}
}

// ScopeOf is the scope of a KoeWire scope and project id (the id is ignored for
// global).
func ScopeOf(kind koewire.KnowledgeScope, projectID *string) Scope {
	if kind == koewire.KnowledgeScopeProject {
		id := ""
		if projectID != nil {
			id = *projectID
		}
		return Project(id)
	}
	return Scope{Kind: kind}
}

// WireProjectID is the scope's project_id for KoeWire frames: nil for global.
func (sc Scope) WireProjectID() *string {
	if sc.Kind != koewire.KnowledgeScopeProject {
		return nil
	}
	id := sc.ProjectID
	return &id
}

func (sc Scope) String() string {
	if sc.Kind == koewire.KnowledgeScopeProject {
		return "project/" + sc.ProjectID
	}
	return string(sc.Kind)
}

// Author is who saves: the user (a client), the orchestrator or a session
// (named). What the user saves is reviewed; what an agent saves is not.
type Author struct {
	Kind koewire.KnowledgeAuthor
	// Session is the session's name, for a session author.
	Session string
}

// User is the author of what a client saves.
var User = Author{Kind: koewire.KnowledgeAuthorUser}

// Config configures Open.
type Config struct {
	// Dir is the store's folder (<data>/knowledge).
	Dir string
	// Publisher gets knowledge.upsert and knowledge.removed (none when
	// nil).
	Publisher session.Publisher
	// ProjectExists says whether the engine has a project; a project scope
	// of one it does not have is not_found (every project when nil).
	ProjectExists func(id string) bool
	// ProceduresChanged is told that a scope's procedures (the skills the
	// sessions load) changed: one was created, its text, kind or slug changed,
	// or it was deleted. It is called without the store's lock held.
	ProceduresChanged func(Scope)
	// Log gets the unreadable entries (discarded when nil).
	Log *slog.Logger
	// Now and NewID replace the clock and the entry ids in tests.
	Now   func() time.Time
	NewID func() string
}

// Store is the knowledge base of every scope. The index (entries without
// their bodies) is kept in memory; every change goes to disk under the
// store's lock, in the order the calls arrive, and the index changes only
// when the disk did. It is safe for concurrent use.
type Store struct {
	cfg Config

	mu    sync.Mutex
	index map[Scope][]koewire.KnowledgeEntry
}

// Open loads the index from cfg.Dir (creating the folder when missing).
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
	if cfg.ProjectExists == nil {
		cfg.ProjectExists = func(string) bool { return true }
	}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{cfg: cfg}
	s.index = s.loadIndex()
	return s, nil
}

// valid checks the scope: a known kind and, for a project, a UUID the
// engine has (not_found otherwise, before anything touches the disk).
func (s *Store) valid(sc Scope) (Scope, error) {
	switch sc.Kind {
	case koewire.KnowledgeScopeGlobal:
		return Global(), nil
	case koewire.KnowledgeScopeProject:
		sc = Project(sc.ProjectID)
		if !ids.IsUUID(sc.ProjectID) {
			return sc, fmt.Errorf("%w: project id %q", ErrBadScope, sc.ProjectID)
		}
		if !s.cfg.ProjectExists(sc.ProjectID) {
			return sc, projectNotFound(sc.ProjectID)
		}
		return sc, nil
	}
	return sc, fmt.Errorf("%w: %q", ErrBadScope, sc.Kind)
}

// Folder is the scope's plugin folder (it may not exist yet).
func (s *Store) Folder(sc Scope) string { return s.folder(sc) }

// PluginDirs are the plugin folders a session loads (Claude Code's
// --plugin-dir): the global one and, when projectID is a project's id, the
// project's. Each gets its plugin.json when missing, so a scope without
// entries is loaded all the same and a session started before its first entry
// finds it after a reload. A folder whose manifest cannot be written is left
// out, and logged.
func (s *Store) PluginDirs(projectID string) []string {
	scopes := []Scope{Global()}
	if p := Project(projectID); ids.IsUUID(p.ProjectID) {
		scopes = append(scopes, p)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dirs := make([]string, 0, len(scopes))
	for _, sc := range scopes {
		if err := s.ensureManifest(sc); err != nil {
			s.cfg.Log.Error("knowledge plugin folder not ready", "scope", sc.String(), "err", err)
			continue
		}
		dirs = append(dirs, s.folder(sc))
	}
	return dirs
}

// List is the scope's entries sorted by title, ignoring case, with an
// accented letter beside its plain one.
func (s *Store) List(sc Scope) ([]koewire.KnowledgeEntry, error) {
	sc, err := s.valid(sc)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	list := cloneEntries(s.index[sc])
	s.mu.Unlock()
	c := collate.New(language.Und, collate.IgnoreCase)
	slices.SortStableFunc(list, func(a, b koewire.KnowledgeEntry) int {
		return c.CompareString(a.Title, b.Title)
	})
	return list, nil
}

// Document is an entry with its body and attached files.
type Document struct {
	Entry koewire.KnowledgeEntry
	// Body is the Markdown without the frontmatter.
	Body string
	// Folder is the entry's folder; Files are relative to it.
	Folder string
	// Files are the attached files, without SKILL.md, NOTE.md and
	// entry.json, sorted.
	Files []string
}

// Get reads an entry.
func (s *Store) Get(sc Scope, id string) (Document, error) {
	sc, err := s.valid(sc)
	if err != nil {
		return Document{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.findLocked(sc, id)
	if !ok {
		return Document{}, notFound(id)
	}
	body, files, err := s.readDocument(sc, e)
	if err != nil {
		return Document{}, fmt.Errorf("knowledge: read %s: %w", e.Slug, err)
	}
	return Document{Entry: cloneEntry(e), Body: body, Folder: s.entryFolder(sc, e), Files: files}, nil
}

// Find looks an entry up by id or slug in each scope in turn: for the MCP
// tool, whose entry is a UUID or a slug. Scopes that are not valid are
// skipped.
func (s *Store) Find(ref string, scopes []Scope) (Scope, koewire.KnowledgeEntry, bool) {
	ref = ids.Norm(ref)
	isID := ids.IsUUID(ref)
	for _, sc := range scopes {
		sc, err := s.valid(sc)
		if err != nil {
			continue
		}
		s.mu.Lock()
		for _, e := range s.index[sc] {
			if isID && e.ID == ref || !isID && e.Slug == ref {
				s.mu.Unlock()
				return sc, cloneEntry(e), true
			}
		}
		s.mu.Unlock()
	}
	return Scope{}, koewire.KnowledgeEntry{}, false
}

// Draft is what Save changes; nil fields keep the stored value.
type Draft struct {
	// ID is the entry to change; "" creates one.
	ID string
	// NewID is the id of the one it creates, when its client made it. An entry
	// of the scope that already has it is the one Save returns, unchanged:
	// the call was repeated.
	NewID       string
	Kind        *koewire.KnowledgeKind
	Slug        *string
	Title       *string
	Description *string
	// Tags nil keeps them; empty clears them.
	Tags []string
	Body *string
	// BodyEdits change part of the stored body instead of Body (never both):
	// made in order under the store's lock on the body as it is on disk, all
	// or nothing (textedit.Resolve), up to MaxEditedBody bytes. Only for an
	// entry that exists.
	BodyEdits []textedit.Edit
}

// Save creates the entry (no d.ID) or changes it, and publishes
// knowledge.upsert. The entry's author becomes by, and it is reviewed when by
// is the user.
func (s *Store) Save(sc Scope, d Draft, by Author) (koewire.KnowledgeEntry, error) {
	if !by.Kind.Known() {
		return koewire.KnowledgeEntry{}, fmt.Errorf("knowledge: unknown author %q", by.Kind)
	}
	return s.save(sc, d, by, by.Kind == koewire.KnowledgeAuthorUser, false)
}

// SetKind turns an entry into a procedure or a note, keeping its author and
// review mark (moving the folder is not a review of its text).
func (s *Store) SetKind(sc Scope, id string, kind koewire.KnowledgeKind) (koewire.KnowledgeEntry, error) {
	return s.save(sc, Draft{ID: id, Kind: &kind}, Author{}, false, true)
}

// MarkReviewed marks an entry reviewed without touching its text or author.
// An entry already reviewed is returned as it is, and nothing is published.
func (s *Store) MarkReviewed(sc Scope, id string) (koewire.KnowledgeEntry, error) {
	sc, err := s.valid(sc)
	if err != nil {
		return koewire.KnowledgeEntry{}, err
	}
	s.mu.Lock()
	e, ok := s.findLocked(sc, id)
	s.mu.Unlock()
	if !ok {
		return koewire.KnowledgeEntry{}, notFound(id)
	}
	if e.Reviewed {
		return cloneEntry(e), nil
	}
	return s.save(sc, Draft{ID: e.ID}, authorOf(e), true, false)
}

// MaxEditedBody is the most bytes an entry's body may have after its edits
// (Draft.BodyEdits): the most a whole save can carry, since every save
// reaches the engine in one KoeWire frame.
const MaxEditedBody = koewire.MaxFrameBytes

// save is Save, SetKind and MarkReviewed. keep keeps the stored author and
// review mark (SetKind).
func (s *Store) save(sc Scope, d Draft, by Author, reviewed, keep bool) (koewire.KnowledgeEntry, error) {
	sc, err := s.valid(sc)
	if err != nil {
		return koewire.KnowledgeEntry{}, err
	}
	if d.Kind != nil && !d.Kind.Known() {
		return koewire.KnowledgeEntry{}, fmt.Errorf("%w: %q", ErrBadKind, *d.Kind)
	}
	s.mu.Lock()
	if d.NewID != "" {
		if have, where, ok := s.anywhereLocked(d.NewID); ok {
			s.mu.Unlock()
			if where != sc {
				return koewire.KnowledgeEntry{}, ids.ErrTaken
			}
			return have, nil
		}
	}
	entry, procedures, err := s.saveLocked(sc, d, by, reviewed, keep)
	s.mu.Unlock()
	if err != nil {
		return koewire.KnowledgeEntry{}, err
	}
	s.publish(sc, &koewire.KnowledgeUpsert{Scope: sc.Kind, ProjectID: sc.WireProjectID(), Entry: cloneEntry(entry)})
	if procedures && s.cfg.ProceduresChanged != nil {
		s.cfg.ProceduresChanged(sc)
	}
	return entry, nil
}

func (s *Store) saveLocked(sc Scope, d Draft, by Author, reviewed, keep bool) (koewire.KnowledgeEntry, bool, error) {
	entries := s.index[sc]
	var previous *koewire.KnowledgeEntry
	if d.ID != "" {
		e, ok := s.findLocked(sc, d.ID)
		if !ok {
			return koewire.KnowledgeEntry{}, false, notFound(d.ID)
		}
		previous = &e
	}

	title := strings.TrimSpace(pick(d.Title, previous, func(e *koewire.KnowledgeEntry) string { return e.Title }))
	summary := strings.TrimSpace(strings.ReplaceAll(
		pick(d.Description, previous, func(e *koewire.KnowledgeEntry) string { return e.Description }), "\n", " "))
	if title == "" {
		return koewire.KnowledgeEntry{}, false, ErrTitleRequired
	}
	if summary == "" {
		return koewire.KnowledgeEntry{}, false, ErrSummaryRequired
	}
	var kind koewire.KnowledgeKind
	switch {
	case d.Kind != nil:
		kind = *d.Kind
	case previous != nil:
		kind = previous.Kind
	default:
		return koewire.KnowledgeEntry{}, false, ErrKindRequired
	}
	if len(d.BodyEdits) > 0 {
		if previous == nil {
			return koewire.KnowledgeEntry{}, false, ErrBodyRequired
		}
		current, err := s.readBodyFile(sc, *previous)
		if err != nil {
			return koewire.KnowledgeEntry{}, false, fmt.Errorf("knowledge: read %s: %w", previous.Slug, err)
		}
		if d.Body, err = textedit.Resolve(d.Body, d.BodyEdits, current, MaxEditedBody); err != nil {
			return koewire.KnowledgeEntry{}, false, err
		}
	}
	if previous == nil && (d.Body == nil || strings.TrimSpace(*d.Body) == "") {
		return koewire.KnowledgeEntry{}, false, ErrBodyRequired
	}

	taken := func(slug string) (bool, error) {
		for _, e := range entries {
			if e.Slug == slug && (previous == nil || e.ID != previous.ID) {
				return true, nil
			}
		}
		if previous != nil && slug == previous.Slug {
			return false, nil
		}
		busy, err := s.occupied(sc, slug, previous)
		if err != nil {
			err = fmt.Errorf("knowledge: write %s: %w", slug, err)
		}
		return busy, err
	}
	var slug string
	if requested := strings.TrimSpace(deref(d.Slug)); requested != "" {
		slug = slugFrom(requested)
		if slug == "" {
			return koewire.KnowledgeEntry{}, false, &textError{ErrInvalidSlug,
				fmt.Sprintf("invalid slug '%s': use lowercase letters, digits and hyphens", requested)}
		}
		busy, err := taken(slug)
		if err != nil {
			return koewire.KnowledgeEntry{}, false, err
		}
		if busy {
			return koewire.KnowledgeEntry{}, false, &textError{ErrSlugTaken,
				fmt.Sprintf("another entry of this scope is already called '%s'", slug)}
		}
	} else if previous != nil {
		slug = previous.Slug
	} else {
		base := slugFrom(title)
		if base == "" {
			base = "entry"
		}
		slug = base
		for n := 2; ; n++ {
			busy, err := taken(slug)
			if err != nil {
				return koewire.KnowledgeEntry{}, false, err
			}
			if !busy {
				break
			}
			suffix := fmt.Sprintf("-%d", n)
			slug = base[:min(len(base), MaxSlugLength-len(suffix))] + suffix
		}
	}

	now := s.cfg.Now().UnixMilli()
	entry := koewire.KnowledgeEntry{
		Kind:        kind,
		Slug:        slug,
		Title:       title,
		Description: summary,
		UpdatedAt:   now,
		Author:      by.Kind,
		Reviewed:    reviewed,
	}
	if by.Kind == koewire.KnowledgeAuthorSession {
		name := by.Session
		entry.AuthorSession = &name
	}
	tags := d.Tags
	if previous != nil {
		entry.ID = previous.ID
		entry.CreatedAt = previous.CreatedAt
		if tags == nil {
			tags = previous.Tags
		}
		if keep {
			entry.Author, entry.AuthorSession, entry.Reviewed = previous.Author, previous.AuthorSession, previous.Reviewed
		}
	} else {
		if entry.ID = d.NewID; entry.ID == "" {
			entry.ID = strings.ToLower(s.cfg.NewID())
		}
		entry.CreatedAt = now
	}
	entry.Tags = normalizedTags(tags)

	if err := s.writeEntry(sc, entry, d.Body, previous); err != nil {
		// The index is untouched: it changes only once the disk did.
		s.cfg.Log.Error("knowledge write failed", "scope", sc.String(), "slug", entry.Slug, "err", err)
		return koewire.KnowledgeEntry{}, false, fmt.Errorf("knowledge: write %s: %w", entry.Slug, err)
	}
	next := slices.Clone(entries)
	if i := slices.IndexFunc(next, func(e koewire.KnowledgeEntry) bool { return e.ID == entry.ID }); i >= 0 {
		next[i] = entry
	} else {
		next = append(next, entry)
	}
	s.index[sc] = next

	touchesText := previous == nil || d.Kind != nil || d.Slug != nil || d.Title != nil ||
		d.Description != nil || d.Body != nil || d.Tags != nil
	procedures := touchesText && (kind == koewire.KnowledgeKindProcedure ||
		previous != nil && previous.Kind == koewire.KnowledgeKindProcedure)
	return entry, procedures, nil
}

// Delete moves the entry's folder to the engine's trash and publishes
// knowledge.removed.
func (s *Store) Delete(sc Scope, id string) error {
	sc, err := s.valid(sc)
	if err != nil {
		return err
	}
	s.mu.Lock()
	e, ok := s.findLocked(sc, id)
	if !ok {
		s.mu.Unlock()
		return notFound(id)
	}
	if err := s.trash(sc, e); err != nil {
		s.mu.Unlock()
		s.cfg.Log.Error("knowledge trash failed", "scope", sc.String(), "slug", e.Slug, "err", err)
		return fmt.Errorf("knowledge: trash %s: %w", e.Slug, err)
	}
	s.index[sc] = slices.DeleteFunc(slices.Clone(s.index[sc]), func(x koewire.KnowledgeEntry) bool { return x.ID == e.ID })
	if len(s.index[sc]) == 0 {
		delete(s.index, sc)
	}
	s.mu.Unlock()
	s.publish(sc, &koewire.KnowledgeRemoved{Scope: sc.Kind, ProjectID: sc.WireProjectID(), EntryID: e.ID})
	if e.Kind == koewire.KnowledgeKindProcedure && s.cfg.ProceduresChanged != nil {
		s.cfg.ProceduresChanged(sc)
	}
	return nil
}

// Search ranks the entries of scopes that contain every word of query (see
// Tokens), at most limit (DefaultSearchLimit when limit <= 0). A query
// without words finds nothing.
func (s *Store) Search(query string, scopes []Scope, limit int) ([]koewire.KnowledgeHit, error) {
	valid := make([]Scope, 0, len(scopes))
	for _, sc := range scopes {
		v, err := s.valid(sc)
		if err != nil {
			return nil, err
		}
		valid = append(valid, v)
	}
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	hits := []koewire.KnowledgeHit{}
	tokens := Tokens(query)
	if len(tokens) == 0 {
		return hits, nil
	}
	s.mu.Lock()
	found := s.searchLocked(tokens, valid)
	s.mu.Unlock()
	for _, h := range found[:min(len(found), limit)] {
		hits = append(hits, koewire.KnowledgeHit{
			Scope: h.scope.Kind, ProjectID: h.scope.WireProjectID(),
			Entry: cloneEntry(h.entry), Score: int64(h.score), Snippet: h.snippet,
		})
	}
	return hits, nil
}

// findLocked is the scope's entry with id. s.mu is held.
func (s *Store) findLocked(sc Scope, id string) (koewire.KnowledgeEntry, bool) {
	id = ids.Norm(id)
	for _, e := range s.index[sc] {
		if e.ID == id {
			return e, true
		}
	}
	return koewire.KnowledgeEntry{}, false
}

// anywhereLocked is the entry id of any scope, and its scope.
func (s *Store) anywhereLocked(id string) (koewire.KnowledgeEntry, Scope, bool) {
	for sc := range s.index {
		if e, ok := s.findLocked(sc, id); ok {
			return e, sc, true
		}
	}
	return koewire.KnowledgeEntry{}, Scope{}, false
}

func (s *Store) publish(sc Scope, ev koewire.Message) {
	if s.cfg.Publisher == nil {
		return
	}
	t := session.Topic{Kind: session.TopicEngine}
	if sc.Kind == koewire.KnowledgeScopeProject {
		t = session.ProjectTopic(sc.ProjectID)
	}
	s.cfg.Publisher.Publish(session.Event{Topic: t, Frame: ev, Time: s.cfg.Now()})
}

// normalizedTags are the tags trimmed, in lower case, without blanks or
// repeats, in their order.
func normalizedTags(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func authorOf(e koewire.KnowledgeEntry) Author {
	return Author{Kind: e.Author, Session: deref(e.AuthorSession)}
}

func pick(v *string, previous *koewire.KnowledgeEntry, field func(*koewire.KnowledgeEntry) string) string {
	if v != nil {
		return *v
	}
	if previous != nil {
		return field(previous)
	}
	return ""
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func cloneEntry(e koewire.KnowledgeEntry) koewire.KnowledgeEntry {
	e.Tags = slices.Clone(e.Tags)
	if e.AuthorSession != nil {
		name := *e.AuthorSession
		e.AuthorSession = &name
	}
	return e
}

func cloneEntries(list []koewire.KnowledgeEntry) []koewire.KnowledgeEntry {
	out := make([]koewire.KnowledgeEntry, 0, len(list))
	for _, e := range list {
		out = append(out, cloneEntry(e))
	}
	return out
}
