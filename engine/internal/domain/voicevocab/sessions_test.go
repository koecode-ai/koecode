// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package voicevocab

import (
	"fmt"
	"slices"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

const (
	p1 = "c56a4180-65aa-42ec-a945-5fd21dec0538"
	p2 = "0f8fad5b-d9cb-469f-a165-70867728950e"
)

func sess(name, project string, order int64) koewire.Session {
	s := koewire.Session{Name: name, SortOrder: order}
	if project != "" {
		s.ProjectID = &project
	}
	return s
}

func koe(name string) koewire.Session {
	role := koewire.SessionRoleOrchestrator
	return koewire.Session{Name: name, Role: &role, IsOrchestrator: true}
}

func proj(id, name, context string) koewire.Project {
	p := koewire.Project{ID: id, Name: name}
	if context != "" {
		p.Context = &context
	}
	return p
}

func checkVocabulary(t *testing.T, got Vocabulary, terms, boosted []string) {
	t.Helper()
	check(t, "terms", got.Terms, terms)
	check(t, "boosted", got.Boosted, boosted)
}

// A project's session: its name, Koe and KoeCode, its sessions, its
// folders, its knowledge's tags and its context; the names written as one
// term boosted.
func TestForProject(t *testing.T) {
	sessions := []koewire.Session{
		sess("Motor", p1, 0), sess("Web KoeCode", p1, 1), sess("Otra", p2, 0), sess("CodexNew", p1, 2), koe("Koe"),
	}
	folders := Folders([]koewire.FileEntry{
		{Name: "daemon", IsDir: true}, {Name: "desktop", IsDir: true}, {Name: "docs", IsDir: true},
		{Name: ".github", IsDir: true}, {Name: "README.md"},
	})
	knowledge := []koewire.KnowledgeEntry{{Title: "notas de voz", Tags: []string{"sherpa-onnx"}}}
	got := ForProject(proj(p1, "KoeCode", "Hecho por Think Big Labs."), sessions, folders, knowledge)
	checkVocabulary(t, got,
		[]string{"KoeCode", "Koe", "Motor", "Web KoeCode", "CodexNew", "daemon", "desktop", "sherpa-onnx", "Think Big Labs"},
		[]string{"KoeCode", "Web KoeCode", "CodexNew"})
}

// A project the engine does not know: its sessions' names, without its own.
func TestForProjectUnknown(t *testing.T) {
	got := ForProject(koewire.Project{ID: p1}, []koewire.Session{sess("Motor", p1, 0)}, nil, nil)
	checkVocabulary(t, got, []string{"Koe", "KoeCode", "Motor"}, []string{"KoeCode"})
}

// An engine's state: the followed project's name, sessions, folders,
// knowledge and context; another project's; a session outside any project;
// Koe's.
func feedState(more ...koewire.Session) ([]koewire.Project, []koewire.Session) {
	projects := []koewire.Project{proj(p1, "KoeCode", "El motor corre en Linux con Tauri."), proj(p2, "Orbit Docs", "")}
	sessions := append([]koewire.Session{
		sess("Escritorio", p1, 0), sess("App Mac", p1, 0), sess("Web", p2, 0), sess("Suelta", "", 0), koe("Koe"),
	}, more...)
	return projects, sessions
}

func TestFeedCases(t *testing.T) {
	projects, sessions := feedState()
	checkVocabulary(t, ForProject(projects[0], sessions, nil, nil),
		[]string{"KoeCode", "Koe", "Escritorio", "App Mac", "Linux", "Tauri"}, []string{"KoeCode"})
	folders := Folders([]koewire.FileEntry{{Name: "daemon", IsDir: true}, {Name: ".git", IsDir: true}, {Name: "README.md"}, {Name: "desktop", IsDir: true}})
	knowledge := []koewire.KnowledgeEntry{{Title: "Notas de FluidAudio", Tags: []string{"voice"}}}
	checkVocabulary(t, ForProject(projects[0], sessions, folders, knowledge),
		[]string{"KoeCode", "Koe", "Escritorio", "App Mac", "daemon", "desktop", "voice", "FluidAudio", "Linux", "Tauri"}, []string{"KoeCode"})
	checkVocabulary(t, ForProject(projects[1], sessions, nil, nil), []string{"Orbit Docs", "Koe", "KoeCode", "Web"}, []string{"KoeCode"})
	checkVocabulary(t, NoProject(), []string{"Koe", "KoeCode"}, []string{"KoeCode"})
	checkVocabulary(t, ForKoe(sessions, projects),
		[]string{"Koe", "KoeCode", "Escritorio", "App Mac", "Web", "Suelta", "Orbit Docs"}, []string{"KoeCode"})
}

func TestFeedKoeAtMostKoeNames(t *testing.T) {
	var many []koewire.Session
	for i := range 80 {
		many = append(many, sess(fmt.Sprintf("Sesión%d", i), "", int64(-100+i)))
	}
	projects, sessions := feedState(many...)
	terms := ForKoe(sessions, projects).Terms
	if len(terms) != 2+KoeNames {
		t.Fatalf("len = %d, want %d", len(terms), 2+KoeNames)
	}
	if !slices.Contains(terms, "Sesión0") || slices.Contains(terms, "Orbit Docs") {
		t.Errorf("terms = %q", terms)
	}
}

// Koe's session: sessions in the sidebar's order, then the
// projects not already there.
func TestForKoe(t *testing.T) {
	sessions := []koewire.Session{sess("CodexNew", p1, 2), koe("Koe"), sess("Motor", p1, 0), sess("Escritorio", p1, 1)}
	projects := []koewire.Project{proj(p1, "KoeCode", "Tiene contexto con Tauri."), proj(p2, "Orbit Docs", "")}
	checkVocabulary(t, ForKoe(sessions, projects),
		[]string{"Koe", "KoeCode", "Motor", "Escritorio", "CodexNew", "Orbit Docs"}, []string{"KoeCode", "CodexNew"})
}

// Koe's session: at most 60 names, the sessions first.
func TestForKoeLimit(t *testing.T) {
	sessionsOf := func(n int) []koewire.Session {
		out := []koewire.Session{koe("Koe")}
		for i := range n {
			out = append(out, sess(fmt.Sprintf("Sesion%d", i), p1, int64(i)))
		}
		return out
	}
	projectsOf := func(n int) []koewire.Project {
		var out []koewire.Project
		for i := range n {
			out = append(out, proj(fmt.Sprintf("p%d", i), fmt.Sprintf("Proyecto%d", i), ""))
		}
		return out
	}
	terms := ForKoe(sessionsOf(70), projectsOf(5)).Terms
	want := []string{"Koe", "KoeCode"}
	for i := range 60 {
		want = append(want, fmt.Sprintf("Sesion%d", i))
	}
	check(t, "70 sessions", terms, want)

	terms = ForKoe(sessionsOf(50), projectsOf(12)).Terms
	want = []string{"Koe", "KoeCode"}
	for i := range 50 {
		want = append(want, fmt.Sprintf("Sesion%d", i))
	}
	for i := range 10 {
		want = append(want, fmt.Sprintf("Proyecto%d", i))
	}
	check(t, "50 sessions", terms, want)
}

// Koe's own session name is not a term.
func TestForKoeLeavesItsOwnNameOut(t *testing.T) {
	got := ForKoe([]koewire.Session{koe("Koe Manager"), sess("Motor", p1, 0)}, nil)
	checkVocabulary(t, got, []string{"Koe", "KoeCode", "Motor"}, []string{"KoeCode"})
	// By its role alone, too.
	role := koewire.SessionRoleOrchestrator
	got = ForKoe([]koewire.Session{{Name: "Jefa", Role: &role}}, nil)
	checkVocabulary(t, got, []string{"Koe", "KoeCode"}, []string{"KoeCode"})
}

func TestEqual(t *testing.T) {
	a := NoProject()
	if !Equal(a, NoProject()) {
		t.Error("the same vocabulary is not equal")
	}
	if Equal(a, Vocabulary{Terms: []string{"Koe", "koecode"}, Boosted: []string{"koecode"}}) {
		t.Error("a spelling change is equal")
	}
}
