// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/testutil/realtests"
)

// TestRealClaudeTurns runs, on the real CLI, the cases the provider's turn
// rules stand on, and fails when the CLI changes them: a prompt typed
// mid-turn carries the running turn's prompt_id (it opens no turn), a
// prompt typed as the Stop came carries a new one (a late hook of the
// ended turn would repeat the ended id), and a /compact run to its end
// sends PreCompact and PostCompact with trigger manual and no Stop. It
// runs only with KOECODE_REAL_CLAUDE=1, without -short and with claude
// installed; it makes model requests.
func TestRealClaudeTurns(t *testing.T) {
	realtests.Start(t)
	cases := map[string]recordCase{}
	for _, c := range recordCases {
		cases[c.name] = c
	}
	dir := t.TempDir()
	type hookBody struct {
		PromptID string `json:"prompt_id"`
		Trigger  string `json:"trigger"`
	}
	read := func(t *testing.T, name string) (hooks []recordedHook, bodies []hookBody) {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, name, "hooks.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<20), 1<<24)
		for sc.Scan() {
			var h recordedHook
			if err := json.Unmarshal(sc.Bytes(), &h); err != nil {
				t.Fatal(err)
			}
			var b hookBody
			_ = json.Unmarshal(h.Body, &b)
			hooks, bodies = append(hooks, h), append(bodies, b)
		}
		return hooks, bodies
	}
	prompts := func(hooks []recordedHook, bodies []hookBody) (ids []string) {
		for i, h := range hooks {
			if h.Hook == "UserPromptSubmit" {
				ids = append(ids, bodies[i].PromptID)
			}
		}
		return ids
	}

	t.Run("mid-turn", func(t *testing.T) {
		recordClaudeCase(t, cases["mid-turn"], filepath.Join(dir, "mid-turn"))
		ids := prompts(read(t, "mid-turn"))
		if len(ids) != 2 || ids[0] == "" || ids[0] != ids[1] {
			t.Fatalf("prompt ids = %q, want the running turn's twice", ids)
		}
	})
	t.Run("after-stop", func(t *testing.T) {
		recordClaudeCase(t, cases["after-stop"], filepath.Join(dir, "after-stop"))
		ids := prompts(read(t, "after-stop"))
		if len(ids) != 2 || ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
			t.Fatalf("prompt ids = %q, want two different ones", ids)
		}
	})
	t.Run("compact-done", func(t *testing.T) {
		recordClaudeCase(t, cases["compact-done"], filepath.Join(dir, "compact-done"))
		hooks, bodies := read(t, "compact-done")
		typed, manual := -1, 0
		for i, h := range hooks {
			switch h.Hook {
			case "(typed)":
				if string(h.Body) == `{"prompt":"/compact"}` {
					typed = i
				}
			case "PreCompact", "PostCompact":
				if bodies[i].Trigger == "manual" {
					manual++
				}
			case "Stop":
				if typed >= 0 {
					t.Fatal("a Stop came after /compact")
				}
			}
		}
		if typed < 0 || manual != 2 {
			t.Fatalf("typed at %d, manual compaction hooks %d", typed, manual)
		}
	})
}
