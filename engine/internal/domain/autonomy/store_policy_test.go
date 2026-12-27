// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A delegation.json of every earlier format (the previous engine's
// delegation policy, Koe's modes, a file without the policy object) keeps
// its pause and Koe's agent, is never set aside as unreadable, and is
// rewritten without the rest.
func TestStorePolicyAnyFormat(t *testing.T) {
	cases := []struct {
		file   string
		paused bool
		agent  string
	}{
		{"agent-no-mode.json", false, "codex"},
		{"assistant-rules-note.json", false, ""},
		{"manager-expired.json", false, ""},
		{"manager-paused.json", true, ""},
		{"manager-until.json", false, ""},
		{"manager.json", false, ""},
		{"no-manager-mode.json", false, ""},
		{"no-policy.json", false, ""},
		{"modes-manager.json", false, "claude_code"},
		{"modes-assistant-paused.json", true, "codex"},
		{"odd-values.json", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			dir := t.TempDir()
			b, err := os.ReadFile(filepath.Join("testdata", "delegation", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, PolicyFile)
			if err := os.WriteFile(path, b, 0o600); err != nil {
				t.Fatal(err)
			}
			s := openStore(t, dir)
			if s.Paused() != tc.paused || s.KoeAgent() != tc.agent {
				t.Fatalf("paused %v agent %q; want %v %q", s.Paused(), s.KoeAgent(), tc.paused, tc.agent)
			}
			if m, _ := filepath.Glob(filepath.Join(dir, "delegation.corrupt-*.json")); len(m) != 0 {
				t.Fatalf("set aside as unreadable: %v", m)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var file map[string]json.RawMessage
			if err := json.Unmarshal(raw, &file); err != nil {
				t.Fatal(err)
			}
			for _, k := range slices.Sorted(maps.Keys(file)) {
				if !slices.Contains(policyKeys, k) {
					t.Fatalf("rewritten file keeps %q: %s", k, raw)
				}
			}
			if string(file["version"]) != "1" {
				t.Fatalf("rewritten without the version: %s", raw)
			}
			again := openStore(t, dir)
			if again.Paused() != tc.paused || again.KoeAgent() != tc.agent {
				t.Fatalf("after the rewrite: paused %v agent %q", again.Paused(), again.KoeAgent())
			}
		})
	}
}

// A delegation.json already in the current format is not rewritten.
func TestStorePolicyCurrentNotRewritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, PolicyFile)
	current := []byte(`{"version":1,"paused":true,"koe_agent":"codex"}`)
	if err := os.WriteFile(path, current, 0o600); err != nil {
		t.Fatal(err)
	}
	s := openStore(t, dir)
	if !s.Paused() || s.KoeAgent() != "codex" {
		t.Fatalf("paused %v agent %q", s.Paused(), s.KoeAgent())
	}
	if got, _ := os.ReadFile(path); string(got) != string(current) {
		t.Fatalf("rewritten: %s", got)
	}
}

// The wake settings and the followed sessions of earlier engines are
// deleted when the store opens, and none of what they held comes back.
func TestStoreDeletesRetiredFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		SettingsFile: `{"version":1,"settings":{"isEnabled":true,"kinds":["turn_finished"],"hourlyBudget":3}}`,
		FollowedFile: `{"version":1,"followed":{"entries":{"7c1f0c9a-2d4e-4b8a-9f00-1a2b3c4d5e6f":{"since":"2026-12-01T09:00:00Z"}}}}`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := openStore(t, dir)
	for name := range files {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s not deleted: %v", name, err)
		}
	}
	_ = s
}
