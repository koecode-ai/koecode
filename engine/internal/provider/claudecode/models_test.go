// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// modelCatalog is a catalog run with fakeclaude playing control (nil: its
// default answer), keeping its list in dir/models.json.
func modelCatalog(t *testing.T, control *script.ControlScript, onChange func()) (*ModelCatalog, string) {
	t.Helper()
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "script.json")
	b, err := json.Marshal(script.Script{Control: control})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "plans", "models.json")
	return NewModelCatalog(ModelCatalogOptions{
		Executable: script.Build(t),
		Shell:      "/bin/sh",
		Env:        []string{script.EnvScript + "=" + scriptPath, script.EnvArgs + "=" + filepath.Join(dir, "args.json")},
		File:       file,
		Timeout:    5 * time.Second,
		OnChange:   onChange,
	}), file
}

func values(models []ModelOption) []string {
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.Value
	}
	return out
}

// initialize lists the aliases and pinned versions with their names,
// without default; the list is kept in the data folder and read back.
func TestModelCatalogInitialize(t *testing.T) {
	changed := make(chan struct{}, 4)
	c, file := modelCatalog(t, nil, func() { changed <- struct{}{} })
	if got, want := values(c.Models()), []string{"fable", "opus", "sonnet", "haiku"}; !slices.Equal(got, want) {
		t.Fatalf("before any query: %v, want the fallback %v", got, want)
	}
	c.RefreshIfNeeded()
	c.Wait()
	select {
	case <-changed:
	default:
		t.Fatal("OnChange not called")
	}
	got := c.Models()
	if want := []string{"opus", "sonnet", "claude-haiku-5-5"}; !slices.Equal(values(got), want) {
		t.Fatalf("models %v, want %v", values(got), want)
	}
	if got[0].DisplayName != "Opus" || got[0].ResolvedModel == nil || *got[0].ResolvedModel != "claude-opus-5-5" ||
		got[0].Description == nil || *got[0].Description != "Opus for complex work" {
		t.Fatalf("opus = %+v", got[0])
	}
	if got[2].DisplayName != "Haiku 5.5" || got[2].Description != nil || got[2].ResolvedModel != nil {
		t.Fatalf("pinned version = %+v", got[2])
	}

	// The CLI ran headless in stream-json, with no prompt.
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(file)), "args.json"))
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	if err := json.Unmarshal(b, &args); err != nil {
		t.Fatal(err)
	}
	want := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--no-session-persistence", "--strict-mcp-config", "--settings", `{"disableAllHooks":true}`}
	if !slices.Equal(args, want) {
		t.Fatalf("args %q, want %q", args, want)
	}

	// Kept in the data folder: a new catalog starts from it.
	kept := NewModelCatalog(ModelCatalogOptions{File: file})
	if !slices.Equal(values(kept.Models()), values(got)) {
		t.Fatalf("kept %v, want %v", values(kept.Models()), values(got))
	}

	// Once per start: a second RefreshIfNeeded asks nothing.
	_ = os.Remove(file)
	c.RefreshIfNeeded()
	c.Wait()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("RefreshIfNeeded queried again (err %v)", err)
	}
	// Refresh (refresh_models) always asks; the same list changes nothing.
	c.Refresh()
	c.Wait()
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("Refresh did not query: %v", err)
	}
	select {
	case <-changed:
		t.Fatal("OnChange called for the same list")
	default:
	}
}

// Noise from the login shell before the answer is skipped.
func TestModelCatalogNoise(t *testing.T) {
	c, _ := modelCatalog(t, &script.ControlScript{
		Noise:  "welcome to the shell\n{\"type\":\"system\"}",
		Models: []map[string]any{{"value": "fable", "displayName": "Fable 5.2"}},
	}, nil)
	c.Refresh()
	c.Wait()
	if got := c.Models(); len(got) != 1 || got[0].Value != "fable" || got[0].DisplayName != "Fable 5.2" {
		t.Fatalf("models %+v", got)
	}
}

// When the query fails, the known list stays: the fallback, or the
// one kept from before.
func TestModelCatalogFailure(t *testing.T) {
	for name, control := range map[string]*script.ControlScript{
		"exit":      {Fail: true},
		"no models": {Models: []map[string]any{{"value": "default", "displayName": "Default"}}},
		"hang":      {Hang: true},
	} {
		t.Run(name, func(t *testing.T) {
			changed := false
			c, file := modelCatalog(t, control, func() { changed = true })
			c.opts.Timeout = 500 * time.Millisecond
			start := time.Now()
			c.Refresh()
			c.Wait()
			if time.Since(start) > 4*time.Second {
				t.Fatalf("the query took %v", time.Since(start))
			}
			if got, want := values(c.Models()), []string{"fable", "opus", "sonnet", "haiku"}; !slices.Equal(got, want) {
				t.Fatalf("models %v, want the fallback %v", got, want)
			}
			if changed {
				t.Fatal("OnChange called")
			}
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Fatalf("a failed query saved a list (err %v)", err)
			}
		})
	}

	// A list kept from before survives a failure.
	c, file := modelCatalog(t, &script.ControlScript{Fail: true}, nil)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`[{"value":"opus","displayName":"Opus"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	c = NewModelCatalog(c.opts)
	c.Refresh()
	c.Wait()
	if got := values(c.Models()); !slices.Equal(got, []string{"opus"}) {
		t.Fatalf("models %v, want the kept [opus]", got)
	}
}

// A CLI that cannot start is a failure, not a hang.
func TestQueryModelsMissingCLI(t *testing.T) {
	if _, err := QueryModels(t.Context(), filepath.Join(t.TempDir(), "no-claude"), "/bin/sh", nil); err == nil {
		t.Fatal("no error")
	}
}

func TestParseInitialize(t *testing.T) {
	for _, line := range []string{"", "noise", `{"type":"system"}`, `{"type":"control_response","response":{"request_id":"other"}}`} {
		if _, ok := parseInitialize([]byte(line)); ok {
			t.Fatalf("%q parsed", line)
		}
	}
	models, ok := parseInitialize([]byte(`{"type":"control_response","response":{"subtype":"success","request_id":"koecode-models","response":{"models":[{"value":"default","displayName":"Default"},{"value":"sonnet[1m]"}]}}}`))
	if !ok || len(models) != 1 || models[0].Value != "sonnet[1m]" || models[0].DisplayName != "sonnet[1m]" {
		t.Fatalf("models %+v ok %v", models, ok)
	}
}
