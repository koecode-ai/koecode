// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// reloadingProvider is a stub provider whose sessions count the knowledge
// reloads they are told, and that keeps each session's config.
type reloadingProvider struct {
	*stubProvider
	mu      sync.Mutex
	reloads map[string]int
	cfgs    map[string]provider.SessionConfig
}

func (p *reloadingProvider) Open(ctx context.Context, cfg provider.SessionConfig, h provider.Host) (provider.Session, error) {
	s, err := p.stubProvider.Open(ctx, cfg, h)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.cfgs[cfg.SessionID] = cfg
	p.mu.Unlock()
	return &reloadingSession{stubSession: s.(*stubSession), p: p}, nil
}

func (p *reloadingProvider) count(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reloads[id]
}

type reloadingSession struct {
	*stubSession
	p *reloadingProvider
}

func (s *reloadingSession) ReloadKnowledge(context.Context) error {
	s.p.mu.Lock()
	s.p.reloads[s.cfg.SessionID]++
	s.p.mu.Unlock()
	return nil
}

// TestKnowledgeDirsAndReload, in the session layer: a session gets the
// global knowledge folder and, when it belongs to a project and is not the
// orchestrator, its project's; a change of the global knowledge reloads
// every running session, one of a project only that project's sessions that
// load it, each once and only while idle.
func TestKnowledgeDirsAndReload(t *testing.T) {
	p := &reloadingProvider{stubProvider: newStubProvider(), reloads: map[string]int{}, cfgs: map[string]provider.SessionConfig{}}
	// Claude Code's sessions: /reload-skills is typed into the terminal.
	p.caps = []koewire.ProviderCapability{koewire.ProviderCapabilityPTYTerminal}
	m := newStubManager(t, nil, func(c *session.Config) {
		c.Providers = []provider.Provider{p}
		c.KnowledgeDirs = func(projectID string) []string {
			dirs := []string{"/k/global"}
			if projectID != "" {
				dirs = append(dirs, "/k/projects/"+projectID)
			}
			return dirs
		}
	})
	ctx := context.Background()
	p1, err := m.CreateProject(koewire.Project{Name: "Uno", Color: "blue", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := m.CreateProject(koewire.Project{Name: "Dos", Color: "red", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	start := func(projectID string, orchestrator bool) string {
		t.Helper()
		rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), ProjectID: projectID, NoStart: true})
		if err != nil {
			t.Fatal(err)
		}
		if orchestrator {
			if _, err := m.Store().UpdateSession(rec.ID(), func(r *session.Record) bool {
				r.Session.IsOrchestrator = true
				return true
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.Resume(ctx, rec.ID()); err != nil {
			t.Fatal(err)
		}
		p.session(rec.ID()).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
		waitState(t, m, rec.ID(), session.StateReady)
		return rec.ID()
	}
	a := start(p1.ID, false)  // a session of project 1
	koe := start(p1.ID, true) // the orchestrator, in project 1
	b := start(p2.ID, false)  // a session of project 2
	loose := start("", false) // a session without a project

	dirs := map[string][]string{
		a:     {"/k/global", "/k/projects/" + p1.ID},
		koe:   {"/k/global"},
		b:     {"/k/global", "/k/projects/" + p2.ID},
		loose: {"/k/global"},
	}
	for id, want := range dirs {
		p.mu.Lock()
		got := p.cfgs[id].KnowledgeDirs
		p.mu.Unlock()
		if !slices.Equal(got, want) {
			t.Errorf("session %s: knowledge dirs %v, want %v", id, got, want)
		}
	}

	want := map[string]int{}
	check := func(what string) {
		t.Helper()
		testutil.Eventually(t, what, 5*time.Second, func() bool {
			for _, id := range []string{a, koe, b, loose} {
				if p.count(id) != want[id] {
					return false
				}
			}
			return true
		})
		// Nothing more comes afterwards.
		time.Sleep(50 * time.Millisecond)
		for _, id := range []string{a, koe, b, loose} {
			if got := p.count(id); got != want[id] {
				t.Fatalf("%s: session %s reloaded %d times, want %d", what, id, got, want[id])
			}
		}
	}

	// A project's change: only its sessions that load it (not Koe), in
	// whatever case the id comes.
	m.ReloadKnowledge(strings.ToUpper(p1.ID))
	want[a]++
	check("project 1 reload")

	// A global change while project 2's session works: the idle ones at
	// once; the busy one once its turn ends, once for both changes.
	p.session(b).emit(provider.Event{Kind: provider.EvProcessingStarted})
	waitState(t, m, b, session.StateProcessing)
	m.ReloadKnowledge("")
	m.ReloadKnowledge("")
	want[a] += 2
	want[koe] += 2
	want[loose] += 2
	check("global reload while one session works")
	p.session(b).emit(provider.Event{Kind: provider.EvProcessingFinished})
	want[b]++
	check("the busy session once idle")

	// A held peer message also waits.
	p.session(loose).emit(provider.Event{Kind: provider.EvPeerMessageHeld, Held: true})
	waitHolding(t, m, loose, true)
	m.ReloadKnowledge("")
	want[a]++
	want[koe]++
	want[b]++
	check("global reload while a peer message is held")
	p.session(loose).emit(provider.Event{Kind: provider.EvPeerMessageHeld})
	waitHolding(t, m, loose, false)
	want[loose]++
	check("the session once the peer message is gone")

	// Text in a session's input box also waits (CanTakeInput): /reload-skills
	// would be glued to it.
	p.session(a).holding("un borrador")
	m.ReloadKnowledge("")
	want[koe]++
	want[b]++
	want[loose]++
	check("global reload while a box holds text")
	p.session(a).holding("")
	p.session(a).emit(provider.Event{Kind: provider.EvProcessingStarted})
	p.session(a).emit(provider.Event{Kind: provider.EvProcessingFinished})
	want[a]++
	check("the session once its box is empty")

	// A dialog of the agent open in its terminal also waits: the keys
	// would answer it.
	p.session(a).emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogOther})
	testutil.Eventually(t, "dialog shown", 5*time.Second, func() bool { return !m.MayType(a) })
	m.ReloadKnowledge("")
	want[koe]++
	want[b]++
	want[loose]++
	check("global reload while a dialog is open")
	p.session(a).emit(provider.Event{Kind: provider.EvDialog, Dialog: provider.DialogNone})
	want[a]++
	check("the session once its dialog is closed")
}

// TestReloadKnowledgeWithoutFolders: a manager without knowledge folders
// gives the sessions none and never reloads.
func TestReloadKnowledgeWithoutFolders(t *testing.T) {
	p := &reloadingProvider{stubProvider: newStubProvider(), reloads: map[string]int{}, cfgs: map[string]provider.SessionConfig{}}
	m := newStubManager(t, nil, func(c *session.Config) { c.Providers = []provider.Provider{p} })
	ctx := context.Background()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	p.session(rec.ID()).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
	waitState(t, m, rec.ID(), session.StateReady)
	m.ReloadKnowledge("")
	time.Sleep(50 * time.Millisecond)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reloads[rec.ID()] != 0 || p.cfgs[rec.ID()].KnowledgeDirs != nil {
		t.Fatalf("reloads %d, dirs %v", p.reloads[rec.ID()], p.cfgs[rec.ID()].KnowledgeDirs)
	}
}

func waitState(t *testing.T, m *session.Manager, id string, want session.State) {
	t.Helper()
	testutil.Eventually(t, "session "+string(want), 5*time.Second, func() bool {
		return m.StateOf(id) == want
	})
}
