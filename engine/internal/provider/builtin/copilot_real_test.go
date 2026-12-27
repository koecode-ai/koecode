// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build acp_real && darwin

package builtin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/copilot"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/realtests"
)

func TestRealCopilotTerminal(t *testing.T) {
	budget := realtests.Start(t)
	r := providertest.NewRig(t)
	dir := t.TempDir()
	t.Setenv("COPILOT_HOME", dir)
	work, err := filepath.EvalSymlinks(r.Cwd)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"trustedFolders": []string{work}})
	if err := os.WriteFile(filepath.Join(dir, "config.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "sample.txt"), []byte("CEDAR"), 0600); err != nil {
		t.Fatal(err)
	}
	e, err := New(Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range e.Providers {
		t.Cleanup(func() { _ = p.Close() })
		if p.Kind() != acp.Kind {
			continue
		}
		ps, err := r.Open(p, nil, "test", provider.SessionConfig{Agent: "copilot", GrantTerminalTrust: func(configDir string) error {
			if configDir != dir {
				return provider.ErrFolderUntrusted
			}
			return nil
		}, Cwd: work})
		if err != nil {
			t.Fatal(err)
		}
		s, ok := ps.(*copilot.Session)
		if !ok {
			t.Fatalf("fallback %T", ps)
		}
		s.Attach(r.StartAgent(s, "test", work))
		if err = s.WaitStarted(t.Context()); err != nil {
			t.Fatal(err)
		}
		budget.Prompt(t)
		if err = s.SendPrompt(t.Context(), provider.Prompt{Text: "Use view to read sample.txt and reply only with its contents.", NewTurn: true}); err != nil {
			t.Fatal(err)
		}
		timer := time.After(75 * time.Second)
		var tool, reply bool
		for {
			select {
			case <-timer:
				t.Fatal("timeout")
			case ev, ok := <-s.Events():
				if !ok {
					t.Fatal("closed")
				}
				switch ev.Kind {
				case provider.EvToolStarted:
					tool = true
					t.Log("tool")
				case provider.EvResponse:
					reply = ev.Model != "" && ev.Text != ""
					t.Log("response", ev.Model)
				case provider.EvProcessingFinished:
					if !tool || !reply {
						t.Fatal("missing tool or response")
					}
					return
				}
			}
		}
	}
	t.Fatal("no provider")
}
