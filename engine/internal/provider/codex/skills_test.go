// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// the skills folders of the global and the project's knowledge
// reach Codex as extra roots before its thread opens, only those that
// exist; a reload sets them again, with a folder that appeared
// since, and has Codex read them from disk.
func TestSkillRootsAtOpenAndReload(t *testing.T) {
	r := newRig(t, "")
	global, project := t.TempDir(), t.TempDir()
	globalSkills := filepath.Join(global, provider.SkillsFolder)
	if err := os.MkdirAll(filepath.Join(globalSkills, "release"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := r.mustOpen("s1", provider.SessionConfig{KnowledgeDirs: []string{global, project}})
	providertest.NextEvent(t, s) // started

	methods := script.Methods(t, r.log)
	set, start := slices.Index(methods, methodSkillsExtraRootsSet), slices.Index(methods, "thread/start")
	if set < 0 || start < 0 || set > start {
		t.Fatalf("methods %v: the roots go before thread/start", methods)
	}
	if roots := r.params(methodSkillsExtraRootsSet, 0)["extraRoots"]; !equalRoots(roots, globalSkills) {
		t.Fatalf("roots at open %v, want only %s (the project's has no skills folder)", roots, globalSkills)
	}

	projectSkills := filepath.Join(project, provider.SkillsFolder)
	if err := os.MkdirAll(filepath.Join(projectSkills, "deploy"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.ReloadKnowledge(context.Background()); err != nil {
		t.Fatal(err)
	}
	if roots := r.params(methodSkillsExtraRootsSet, 1)["extraRoots"]; !equalRoots(roots, globalSkills, projectSkills) {
		t.Fatalf("roots at reload %v", roots)
	}
	if p := r.params(methodSkillsList, 0); p["forceReload"] != true {
		t.Fatalf("skills/list %v", p)
	}
}

// A session without knowledge folders sends no roots.
func TestSkillRootsNone(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{KnowledgeDirs: []string{t.TempDir()}})
	providertest.NextEvent(t, s)
	if slices.Contains(script.Methods(t, r.log), methodSkillsExtraRootsSet) {
		t.Fatal("roots sent without any skills folder")
	}
}

func equalRoots(got any, want ...string) bool {
	list, _ := got.([]any)
	if len(list) != len(want) {
		return false
	}
	for i, w := range want {
		if list[i] != w {
			return false
		}
	}
	return true
}
