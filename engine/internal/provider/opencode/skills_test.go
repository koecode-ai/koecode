// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// the skills folders of the global and the project's knowledge
// reach OpenCode in the config the engine injects (skills), only
// those that exist; no file is written in the project.
func TestSkillsInServerConfig(t *testing.T) {
	r := newRig(t)
	global, project, cwd := t.TempDir(), t.TempDir(), t.TempDir()
	globalSkills, projectSkills := filepath.Join(global, provider.SkillsFolder), filepath.Join(project, provider.SkillsFolder)
	for _, d := range []string{globalSkills, projectSkills} {
		if err := os.MkdirAll(filepath.Join(d, "deploy"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	missing := t.TempDir() // a scope without a skills folder
	s, err := r.open("S1", provider.SessionConfig{Cwd: cwd, KnowledgeDirs: []string{global, project, missing}})
	if err != nil {
		t.Fatal(err)
	}
	providertest.NextEvent(t, s)

	var cfg map[string]any
	if err := json.Unmarshal(script.ReadConfig(t, r.log), &cfg); err != nil {
		t.Fatal(err)
	}
	paths, _ := cfg["skills"].([]any)
	if len(paths) != 2 || paths[0] != globalSkills || paths[1] != projectSkills {
		t.Fatalf("skills %v", cfg["skills"])
	}
	if entries, _ := os.ReadDir(cwd); len(entries) != 0 {
		t.Fatalf("files written in the project: %v", entries)
	}

	b, _ := ServerConfig{}.JSON()
	if strings.Contains(string(b), "skills") {
		t.Fatalf("config without knowledge has skills: %s", b)
	}
}
