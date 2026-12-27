// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package voicevocab

import (
	"context"
	"slices"
	"sync"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Engine is what the follower needs of the core; session.Manager
// implements it.
type Engine interface {
	session.Subscriber
	// Sessions is every session's current Session, in the sidebar's order.
	Sessions() []koewire.Session
	// Projects is every project, in their order.
	Projects() []koewire.Project
	// SetVoiceVocabulary sets a session's Session.voice_vocabulary,
	// publishing session.patch only when it changed.
	SetVoiceVocabulary(id string, v koewire.VoiceVocabulary) bool
}

// Deps are what a Follower reads its sources from.
type Deps struct {
	Engine Engine
	// Knowledge is the entries of a project's knowledge (its scope, not
	// the global one); nil reads none.
	Knowledge func(projectID string) []koewire.KnowledgeEntry
	// ListDir is the children of a folder as files.list lists them
	// (workspace.ListDir); a folder it cannot read lists nothing. nil
	// reads no folders.
	ListDir func(path string) []koewire.FileEntry
}

// Follower keeps every session's Session.voice_vocabulary in step with
// its sources. It follows the session bus (session.Follow): an event that
// can change a vocabulary has the sessions it touches worked out again,
// and each one written through SetVoiceVocabulary, which publishes only
// what changed. Its own patches, and every patch of fields the rule does
// not read (activity, title…), change nothing it reads and are skipped:
// no loop. Being cut off for being slow works every session out again.
// Directory reads run independently of the bus and of one another.
type Follower struct {
	d      Deps
	mu     sync.Mutex
	closed bool
	roots  map[string]*listing
	// projectOf is the project of each session (empty: none) as of the
	// event being handled, to know the project a session leaves: kept
	// from the events, in their order, and read anew from the core only
	// when every session is worked out again.
	projectOf map[string]string
	cancel    context.CancelFunc
	done      chan struct{}
}

type listing struct {
	path    string
	folders []string
}

// Start subscribes to the bus, works out every session's vocabulary
// before it returns (so a client that connects after sees it), and then
// follows the bus in its own goroutine until Close.
func Start(d Deps) *Follower {
	f := &Follower{d: d, roots: make(map[string]*listing), projectOf: map[string]string{}, done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	run := session.Follow(ctx, d.Engine, session.SubscribeOptions{}, f.onEvent, f.all)
	f.all()
	go func() {
		defer close(f.done)
		run()
	}()
	return f
}

// Close stops following the bus and waits for the loop to end.
func (f *Follower) Close() {
	f.cancel()
	<-f.done
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

// affected is what an event has worked out again: the sessions of the
// projects named, Koe's when koe, and the sessions named (those outside
// any project).
type affected struct {
	projects map[string]bool
	sessions map[string]bool
	koe      bool
}

func (a *affected) project(id string) {
	if id == "" {
		return
	}
	if a.projects == nil {
		a.projects = map[string]bool{}
	}
	a.projects[ids.Norm(id)] = true
}

func (a *affected) session(id string) {
	if a.sessions == nil {
		a.sessions = map[string]bool{}
	}
	a.sessions[ids.Norm(id)] = true
}

func (a affected) none() bool { return len(a.projects) == 0 && len(a.sessions) == 0 && !a.koe }

// onEvent works out again the vocabularies ev can change.
func (f *Follower) onEvent(ev session.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var a affected
	switch fr := ev.Frame.(type) {
	case *koewire.ProjectUpsert:
		// Its name is in its sessions' vocabulary and in Koe's; its root
		// and context in its sessions'.
		a.project(fr.Project.ID)
		a.koe = true
	case *koewire.ProjectRemoved:
		delete(f.roots, ids.Norm(fr.ProjectID))
		a.project(fr.ProjectID)
		a.koe = true
	case *koewire.SessionUpsert:
		id := ids.Norm(fr.Session.ID)
		a.project(f.projectOf[id])
		f.projectOf[id] = projectID(fr.Session)
		a.project(f.projectOf[id])
		a.session(id)
		a.koe = true
	case *koewire.SessionPatch:
		if status := fr.Changes.Status; status != nil && *status == koewire.SessionStatusRunning {
			a.project(f.projectOf[ids.Norm(fr.SessionID)])
		}
		if !namesChange(fr) {
			break
		}
		id := ids.Norm(fr.SessionID)
		a.project(f.projectOf[id])
		switch {
		case fr.Changes.ProjectID != nil:
			f.projectOf[id] = ids.Norm(*fr.Changes.ProjectID)
			a.project(f.projectOf[id])
		case slices.Contains(fr.Unset, "project_id"):
			f.projectOf[id] = ""
		}
		a.session(id)
		a.koe = true
	case *koewire.SessionRemoved:
		id := ids.Norm(fr.SessionID)
		a.project(f.projectOf[id])
		delete(f.projectOf, id)
		a.koe = true
	case *koewire.KnowledgeUpsert:
		if fr.Scope == koewire.KnowledgeScopeProject && fr.ProjectID != nil {
			a.project(*fr.ProjectID)
		}
	case *koewire.KnowledgeRemoved:
		if fr.Scope == koewire.KnowledgeScopeProject && fr.ProjectID != nil {
			a.project(*fr.ProjectID)
		}
	}
	if !a.none() {
		f.work(&a)
	}
}

// namesChange reports whether p changes something the rule reads of a
// session: its name, its project, its place in the sidebar, or whether it
// is Koe's.
func namesChange(p *koewire.SessionPatch) bool {
	c := p.Changes
	if c.Name != nil || c.ProjectID != nil || c.SortOrder != nil || c.Role != nil || c.IsOrchestrator != nil {
		return true
	}
	return slices.ContainsFunc(p.Unset, func(k string) bool { return k == "project_id" || k == "role" })
}

// all works out every session's vocabulary again.
func (f *Follower) all() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.roots)
	f.work(nil)
}

// work works out again the vocabularies of a (every session's when nil)
// from one reading of the sessions and projects, each project's once, and
// writes them.
func (f *Follower) work(a *affected) {
	sessions := f.d.Engine.Sessions()
	projects := f.d.Engine.Projects()
	if a == nil {
		clear(f.projectOf)
		for _, s := range sessions {
			f.projectOf[ids.Norm(s.ID)] = projectID(s)
		}
	}
	byProject := map[string]Vocabulary{}
	var koe *Vocabulary
	for _, s := range sessions {
		id, pid := ids.Norm(s.ID), projectID(s)
		var v Vocabulary
		switch {
		case session.IsKoe(s):
			if a != nil && !a.koe {
				continue
			}
			if koe == nil {
				koe = new(ForKoe(sessions, projects))
			}
			v = *koe
		case pid != "":
			if a != nil && !a.projects[pid] {
				continue
			}
			pv, ok := byProject[pid]
			if !ok {
				pv = f.forProject(pid, sessions, projects)
				byProject[pid] = pv
			}
			v = pv
		default:
			if a != nil && !a.sessions[id] {
				continue
			}
			v = NoProject()
		}
		f.d.Engine.SetVoiceVocabulary(id, v.KoeWire())
	}
}

// forProject is the vocabulary of the sessions of project pid, read from
// its root folder and its knowledge now.
func (f *Follower) forProject(pid string, sessions []koewire.Session, projects []koewire.Project) Vocabulary {
	project := koewire.Project{ID: pid}
	if i := slices.IndexFunc(projects, func(p koewire.Project) bool { return ids.Norm(p.ID) == pid }); i >= 0 {
		project = projects[i]
		project.ID = pid
	}
	var folders []string
	if project.RootDirectory != nil && *project.RootDirectory != "" && f.d.ListDir != nil {
		root := *project.RootDirectory
		if l := f.roots[pid]; l != nil && l.path == root {
			folders = l.folders
		} else if slices.ContainsFunc(sessions, func(s koewire.Session) bool {
			// A restored session is listed as running before its agent uses the folder.
			return projectID(s) == pid && s.FullPath == root && s.Status == koewire.SessionStatusRunning &&
				(s.Dormant == nil || !*s.Dormant)
		}) {
			l := &listing{path: root}
			f.roots[pid] = l
			go f.readRoot(pid, l)
		} else {
			delete(f.roots, pid)
		}
	} else {
		delete(f.roots, pid)
	}
	var knowledge []koewire.KnowledgeEntry
	if f.d.Knowledge != nil {
		knowledge = f.d.Knowledge(pid)
	}
	return ForProject(project, normProjects(sessions), folders, knowledge)
}

// Only a session running in the root justifies accessing it. Never
// wait for a filesystem call at shutdown or publish an obsolete result.
func (f *Follower) readRoot(pid string, l *listing) {
	folders := Folders(f.d.ListDir(l.path))
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.roots[pid] != l {
		return
	}
	l.folders = folders
	var a affected
	a.project(pid)
	f.work(&a)
}

// projectID is the session's project, normalized (empty: none).
func projectID(s koewire.Session) string {
	if s.ProjectID == nil {
		return ""
	}
	return ids.Norm(*s.ProjectID)
}

// normProjects is sessions with their project ids normalized, as
// ForProject compares them.
func normProjects(sessions []koewire.Session) []koewire.Session {
	out := make([]koewire.Session, len(sessions))
	for i, s := range sessions {
		if s.ProjectID != nil {
			s.ProjectID = new(ids.Norm(*s.ProjectID))
		}
		out[i] = s
	}
	return out
}

// KoeWire is v as Session.voice_vocabulary carries it: both lists present,
// sharing no memory with v.
func (v Vocabulary) KoeWire() koewire.VoiceVocabulary {
	return koewire.VoiceVocabulary{Terms: append([]string{}, v.Terms...), Boosted: append([]string{}, v.Boosted...)}
}
