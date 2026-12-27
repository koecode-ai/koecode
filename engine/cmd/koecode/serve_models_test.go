// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func modelValues(models []koewire.PlanModelOption) []string {
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.Value
	}
	return out
}

// engine.power answers the machine's power source, watched while a client
// of the user's is connected.
func TestServePower(t *testing.T) {
	r := startServeHooks(t, script.Script{}, nil)
	c := r.dialKoeWire(t)
	rpctest.Decode[koewire.EnginePowerResult](t, c.Call(koewire.MethodEnginePower, &koewire.EnginePowerParams{}))
	if !r.engine.userClientConnected() {
		t.Error("a KoeWire client is connected, but the power source is not watched")
	}
}

// catalogModels are the models of the catalogue entry with that id.
func catalogModels(agents []koewire.CatalogAgent, id string) []string {
	for _, a := range agents {
		if a.ID == id {
			return modelValues(a.Models)
		}
	}
	return nil
}

// A client that never opens the Plan tab (Settings › Agents, New Session)
// still gets Claude Code's real models: the first agents.list asks the
// installed Claude Code in the background, and agents.changed brings its
// entry with them; the next list has them too, and they are kept in
// <data>/plans/models.json.
func TestServeAgentsListAsksClaudeCodeForItsModels(t *testing.T) {
	dir := t.TempDir()
	controlScript := filepath.Join(dir, "control.json")
	if err := (script.Script{Control: &script.ControlScript{Models: []map[string]any{
		{"value": "default", "displayName": "Default"},
		{"value": "opus", "displayName": "Opus 5.5", "resolvedModel": "claude-opus-5-5"},
		{"value": "claude-sonnet-5-5", "displayName": "Sonnet 5.5"},
	}}}).Write(controlScript); err != nil {
		t.Fatal(err)
	}
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) {
		h.printExecutable = script.Build(t)
		h.printShell = "/bin/sh"
		h.printEnv = []string{script.EnvScript + "=" + controlScript}
	})
	c := r.dialKoeWire(t)

	// The query starts before the answer is built, so its agents.changed
	// may reach the client before the rpc_result: keep what came first.
	res, before := c.CallKeep(koewire.MethodAgentsList, &koewire.AgentsListParams{})
	first := rpctest.Decode[koewire.AgentsListResult](t, res)
	if got := catalogModels(first.Agents, "claude_code"); !slices.Equal(got, []string{"fable", "opus", "sonnet", "haiku"}) {
		t.Fatalf("models before Claude Code answers: %v", got)
	}
	// Wait for Claude Code's answer itself (its agents.changed is published
	// before Wait returns): the expectation's deadline below only stops a
	// hang.
	r.engine.models.Wait()
	t.Cleanup(func() {
		if t.Failed() {
			log, _ := os.ReadFile(r.engine.logPath)
			t.Logf("engine log:\n%s", log)
		}
	})
	want := []string{"opus", "claude-sonnet-5-5"}
	changed, _ := testclient.ExpectKoeWireAfter(t, c, before, func(m *koewire.AgentsChanged) bool {
		return slices.Equal(catalogModels(m.Agents, "claude_code"), want)
	})
	if changed == nil {
		t.Fatal("no agents.changed with Claude Code's models")
	}
	again := rpctest.Decode[koewire.AgentsListResult](t, c.Call(koewire.MethodAgentsList, &koewire.AgentsListParams{}))
	if got := catalogModels(again.Agents, "claude_code"); !slices.Equal(got, want) {
		t.Fatalf("models after Claude Code answered: %v", got)
	}
	b, err := os.ReadFile(filepath.Join(r.engine.dirs.State, plans.DirName, modelsFile))
	if err != nil {
		t.Fatalf("models not kept: %v", err)
	}
	if !strings.Contains(string(b), `"claude-sonnet-5-5"`) || strings.Contains(string(b), `"default"`) {
		t.Fatalf("models.json %s", b)
	}
}
