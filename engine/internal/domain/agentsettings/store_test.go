// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentsettings

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// fakeCatalog is a catalogue of fixed agents.
type fakeCatalog struct {
	mu     sync.Mutex
	agents []provider.AgentInfo
}

func (c *fakeCatalog) List(context.Context) []provider.AgentInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.agents)
}

func (c *fakeCatalog) Lookup(ctx context.Context, id string) (provider.AgentInfo, bool) {
	return lookup(c.List(ctx), id)
}

func (c *fakeCatalog) Add(context.Context, string, string, []string) (provider.AgentInfo, error) {
	return provider.AgentInfo{}, errors.New("not in the test")
}

func (c *fakeCatalog) Remove(_ context.Context, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.agents = slices.DeleteFunc(c.agents, func(a provider.AgentInfo) bool { return a.ID == id })
	return nil
}

func (c *fakeCatalog) set(id string, fn func(*provider.AgentInfo)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.agents {
		if c.agents[i].ID == id {
			fn(&c.agents[i])
		}
	}
}

const (
	OpenCode   = string(koewire.AgentProviderOpencode)
	codex      = "codex"
	gemini     = "gemini"
	manualOnly = "manualOnly"
)

func catalog() *fakeCatalog {
	all := provider.AllPermissionModes()
	return &fakeCatalog{agents: []provider.AgentInfo{
		{ID: ClaudeCode, Name: "Claude Code", Kind: koewire.AgentProviderClaudeCode, Available: true, Unattended: true,
			PermissionModes: all, DefaultPermissionMode: koewire.PermissionModeDefault,
			Models: []provider.AgentModel{{ID: "opus", Name: "Opus"}, {ID: "sonnet", Name: "Sonnet"}}},
		{ID: codex, Name: "Codex", Kind: koewire.AgentProviderCodex, Available: true, Unattended: true,
			PermissionModes:       []koewire.PermissionMode{koewire.PermissionModeAutoMode, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions},
			DefaultPermissionMode: koewire.PermissionModeAutoMode},
		{ID: OpenCode, Name: "OpenCode", Kind: koewire.AgentProviderOpencode, Available: true, Unattended: true,
			PermissionModes: all, DefaultPermissionMode: koewire.PermissionModeDefault},
		{ID: gemini, Name: "Gemini CLI", Kind: koewire.AgentProviderAcp, Available: true, Unattended: true,
			PermissionModes: []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModeAutoMode}, DefaultPermissionMode: koewire.PermissionModeDefault},
		{ID: manualOnly, Name: "ManualOnly", Kind: koewire.AgentProviderAcp, Available: false, Unattended: false,
			PermissionModes: []koewire.PermissionMode{koewire.PermissionModeDefault}, DefaultPermissionMode: koewire.PermissionModeDefault},
	}}
}

func open(t *testing.T, dir string, c provider.AgentCatalog) (*Store, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	s, err := Open(dir, c, slog.New(slog.NewTextHandler(&buf, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s, &buf
}

func agent(t *testing.T, s Settings, id string) AgentConfig {
	t.Helper()
	c, ok := s.Agent(id)
	if !ok {
		t.Fatalf("no entry for %s", id)
	}
	return c
}

func TestDefaults(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t, t.TempDir(), catalog())
	got := s.Settings(ctx)
	if got.SessionAgent != ClaudeCode || got.PlanAgent != ClaudeCode || got.CoAuthorship {
		t.Fatalf("common defaults: %+v", got)
	}
	if len(got.Agents) != 5 {
		t.Fatalf("one entry per catalogue agent, got %d", len(got.Agents))
	}
	c := agent(t, got, codex)
	if c.PermissionMode != "" || c.EffectivePermissionMode != koewire.PermissionModeAutoMode || c.Model != "" || c.EffectiveModel != "" {
		t.Errorf("codex defaults: %+v", c)
	}
	if !c.NewSession || !c.Plans {
		t.Errorf("codex switches: %+v", c)
	}
	if cur := agent(t, got, manualOnly); cur.Plans {
		t.Errorf("an agent that does not run unattended is never allowed in plans: %+v", cur)
	}
	if s.CoAuthorship() {
		t.Error("co-authorship is added by default; it is left out")
	}
}

func TestDefaultSessionAgentWithoutClaudeCode(t *testing.T) {
	ctx := context.Background()
	c := catalog()
	c.set(ClaudeCode, func(i *provider.AgentInfo) { i.Available = false })
	s, _ := open(t, t.TempDir(), c)
	if got := s.SessionAgent(ctx); got != codex {
		t.Fatalf("Claude Code not installed: the first agent that runs, got %s", got)
	}
	c.set(ClaudeCode, func(i *provider.AgentInfo) { i.Available, i.Login = true, provider.AgentLoginRequired })
	if got := s.PlanAgent(ctx); got != codex {
		t.Fatalf("Claude Code asks to sign in: the first agent that runs, got %s", got)
	}
	c.set(ClaudeCode, func(i *provider.AgentInfo) { i.Login = provider.AgentLoginOK })
	if got := s.SessionAgent(ctx); got != ClaudeCode {
		t.Fatalf("Claude Code installed and signed in is the default, got %s", got)
	}
	// Hidden from «New session», Claude Code is not the default of sessions.
	if _, _, err := s.Update(ctx, Update{Agents: []AgentUpdate{{ID: ClaudeCode, NewSession: new(false)}}}); err != nil {
		t.Fatal(err)
	}
	if got := s.SessionAgent(ctx); got != codex {
		t.Fatalf("hidden Claude Code: got %s", got)
	}
}

func TestDefaultPrefersStableACP(t *testing.T) {
	c := catalog()
	c.agents = c.agents[3:]
	c.agents[0].Preview = true
	c.agents[1].Available, c.agents[1].Unattended = true, true
	s, _ := open(t, t.TempDir(), c)
	if got := s.Settings(t.Context()); got.SessionAgent != manualOnly || got.PlanAgent != manualOnly {
		t.Fatalf("stable agent after preview: %+v", got)
	}
	c.agents[1].Available = false
	if got := s.Settings(t.Context()); got.SessionAgent != gemini || got.PlanAgent != gemini {
		t.Fatalf("only preview available: %+v", got)
	}
}

func TestUpdatePersistsAndResets(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c := catalog()
	s, _ := open(t, dir, c)
	plan := koewire.PermissionModePlan
	got, ch, err := s.Update(ctx, Update{
		SessionAgent: new(codex), PlanAgent: new(OpenCode), CoAuthorship: new(false),
		Agents: []AgentUpdate{
			{ID: codex, PermissionMode: &plan},
			{ID: ClaudeCode, Model: new("opus")},
			{ID: manualOnly, NewSession: new(false)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ch.Any || !ch.Catalog {
		t.Errorf("changes: %+v", ch)
	}
	if got.SessionAgent != codex || got.PlanAgent != OpenCode || got.CoAuthorship || s.CoAuthorship() {
		t.Errorf("common: %+v", got)
	}
	if a := agent(t, got, codex); a.EffectivePermissionMode != plan || a.PermissionMode != plan {
		t.Errorf("codex mode: %+v", a)
	}
	if data, _ := os.ReadFile(s.Path()); strings.Contains(string(data), "make lint") {
		t.Errorf("the command list was saved: %s", data)
	}

	// The file is private and survives a restart.
	fi, err := os.Stat(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode().Perm())
	}
	if di, _ := os.Stat(dir); runtime.GOOS != "windows" && di.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", di.Mode().Perm())
	}
	again, _ := open(t, dir, c)
	reread := again.Settings(ctx)
	if reread.SessionAgent != codex || agent(t, reread, ClaudeCode).EffectiveModel != "opus" || agent(t, reread, manualOnly).NewSession {
		t.Fatalf("after a restart: %+v", reread)
	}
	if mode, model := again.LaunchDefaults(agent0(c, ClaudeCode)); mode != koewire.PermissionModeDefault || model != "opus" {
		t.Errorf("launch defaults of Claude Code: %s %s", mode, model)
	}

	// Per-field and per-agent resets.
	got, _, err = again.Update(ctx, Update{
		Reset:  []Field{FieldSessionAgent, FieldCoAuthorship},
		Agents: []AgentUpdate{{ID: codex, ResetAll: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionAgent != ClaudeCode || got.SessionAgentSaved != "" || got.CoAuthorship || got.CoAuthorshipSaved {
		t.Errorf("common reset: %+v", got)
	}
	if a := agent(t, got, codex); a.PermissionMode != "" || a.EffectivePermissionMode != koewire.PermissionModeAutoMode {
		t.Errorf("codex reset to the catalogue's mode: %+v", a)
	}

	// The same values again change nothing.
	if _, ch, err := again.Update(ctx, Update{PlanAgent: new(OpenCode)}); err != nil || ch.Any {
		t.Errorf("no-op update: %+v %v", ch, err)
	}
}

func agent0(c *fakeCatalog, id string) provider.AgentInfo {
	info, _ := c.Lookup(context.Background(), id)
	return info
}

func TestUpdateRejects(t *testing.T) {
	ctx := context.Background()
	bypass := koewire.PermissionModeDefault
	cases := []struct {
		name string
		u    Update
		code string
	}{
		{"unknown agent", Update{Agents: []AgentUpdate{{ID: "nope", NewSession: new(false)}}}, "agent_unknown"},
		{"unknown default", Update{SessionAgent: new("nope")}, "agent_unknown"},
		{"mode not offered", Update{Agents: []AgentUpdate{{ID: codex, PermissionMode: &bypass}}}, "agent_settings_mode_not_offered"},
		{"model not offered", Update{Agents: []AgentUpdate{{ID: ClaudeCode, Model: new("gpt")}}}, "agent_settings_model_not_offered"},
		{"no models", Update{Agents: []AgentUpdate{{ID: codex, Model: new("o3")}}}, "agent_settings_no_models"},
		{"hidden default", Update{SessionAgent: new(gemini), Agents: []AgentUpdate{{ID: gemini, NewSession: new(false)}}}, "agent_settings_default_hidden"},
		{"plan default not allowed", Update{PlanAgent: new(gemini), Agents: []AgentUpdate{{ID: gemini, Plans: new(false)}}}, "agent_settings_default_not_in_plans"},
		{"plan default not unattended", Update{PlanAgent: new(manualOnly)}, "agent_settings_default_not_in_plans"},
		{"not unattended", Update{Agents: []AgentUpdate{{ID: manualOnly, Plans: new(true)}}}, "agent_settings_not_unattended"},
		{"one bad of several", Update{CoAuthorship: new(false), Agents: []AgentUpdate{{ID: ClaudeCode, NewSession: new(false)}, {ID: codex, Model: new("x")}}}, "agent_settings_no_models"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := open(t, t.TempDir(), catalog())
			before := s.Settings(ctx)
			_, _, err := s.Update(ctx, tc.u)
			var code string
			var se *Error
			var ae *provider.AgentError
			switch {
			case errors.As(err, &se):
				code = se.Text.Code
			case errors.As(err, &ae):
				code = ae.Text.Code
			}
			if code != tc.code || se != nil && !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v (%q), want %s", err, code, tc.code)
			}
			if after := s.Settings(ctx); !equal(before, after) {
				t.Errorf("a rejected update changed the settings: %+v", after)
			}
			if _, err := os.Stat(s.Path()); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a rejected update wrote the file: %v", err)
			}
		})
	}
	// Hiding the saved default agent is rejected too.
	s, _ := open(t, t.TempDir(), catalog())
	if _, _, err := s.Update(ctx, Update{SessionAgent: new(gemini)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Update(ctx, Update{Agents: []AgentUpdate{{ID: gemini, NewSession: new(false)}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("hiding the default session agent: %v", err)
	}
}

func equal(a, b Settings) bool {
	if a.SessionAgent != b.SessionAgent || a.PlanAgent != b.PlanAgent || a.CoAuthorship != b.CoAuthorship {
		return false
	}
	return !diff(a, b).Any
}

func TestStaleSavedValues(t *testing.T) {
	ctx := context.Background()
	c := catalog()
	s, buf := open(t, t.TempDir(), c)
	auto := koewire.PermissionModeAutoMode
	if _, _, err := s.Update(ctx, Update{Agents: []AgentUpdate{{ID: gemini, PermissionMode: &auto}, {ID: ClaudeCode, Model: new("sonnet")}}}); err != nil {
		t.Fatal(err)
	}
	// A new version no longer offers them.
	c.set(gemini, func(i *provider.AgentInfo) {
		i.PermissionModes = []koewire.PermissionMode{koewire.PermissionModeDefault}
	})
	c.set(ClaudeCode, func(i *provider.AgentInfo) { i.Models = i.Models[:1] })
	got := s.Settings(ctx)
	if a := agent(t, got, gemini); a.PermissionMode != auto || a.EffectivePermissionMode != koewire.PermissionModeDefault {
		t.Errorf("saved mode kept, catalogue's applies: %+v", a)
	}
	if a := agent(t, got, ClaudeCode); a.Model != "sonnet" || a.EffectiveModel != "" {
		t.Errorf("saved model kept, agent's choice applies: %+v", a)
	}
	mode, _ := s.LaunchDefaults(agent0(c, gemini))
	_, model := s.LaunchDefaults(agent0(c, ClaudeCode))
	if mode != koewire.PermissionModeDefault || model != "" {
		t.Errorf("launch defaults: %s %q", mode, model)
	}
	if n := strings.Count(buf.String(), "no longer offers"); n != 2 {
		t.Errorf("one log line per stale value, got %d:\n%s", n, buf)
	}
}

func TestImport(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t, t.TempDir(), catalog())
	bypass := koewire.PermissionModeBypassPermissions
	got, done, ch, err := s.Import(ctx, Import{PermissionMode: &bypass, CoAuthorship: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	if !done.PermissionMode || !done.CoAuthorship || !ch.Any || !ch.Catalog {
		t.Fatalf("first import: %+v %+v", done, ch)
	}
	if a := agent(t, got, ClaudeCode); a.PermissionMode != bypass || got.CoAuthorship {
		t.Fatalf("imported: %+v", got)
	}
	// Again: nothing changes.
	again, done, ch, err := s.Import(ctx, Import{PermissionMode: &bypass, CoAuthorship: new(false)})
	if err != nil || done.PermissionMode || done.CoAuthorship || ch.Any || !equal(got, again) {
		t.Fatalf("second import: %+v %+v %v", done, ch, err)
	}

	// A value another client saved first is kept.
	s2, _ := open(t, t.TempDir(), catalog())
	plan := koewire.PermissionModePlan
	if _, _, err := s2.Update(ctx, Update{Agents: []AgentUpdate{{ID: ClaudeCode, PermissionMode: &plan}}}); err != nil {
		t.Fatal(err)
	}
	got, done, _, err = s2.Import(ctx, Import{PermissionMode: &bypass, CoAuthorship: new(true)})
	if err != nil || done.PermissionMode || !done.CoAuthorship || agent(t, got, ClaudeCode).PermissionMode != plan || !got.CoAuthorshipSaved {
		t.Fatalf("import over a saved mode: %+v %+v %v", done, got, err)
	}

	// "default" is saved as such; a mode Claude Code does not offer is skipped.
	c := catalog()
	c.set(ClaudeCode, func(i *provider.AgentInfo) {
		i.PermissionModes = []koewire.PermissionMode{koewire.PermissionModeDefault}
	})
	s3, _ := open(t, t.TempDir(), c)
	_, done, _, err = s3.Import(ctx, Import{PermissionMode: &bypass, CoAuthorship: new(true)})
	if err != nil || done.PermissionMode || !done.CoAuthorship {
		t.Fatalf("mode not offered: %+v %v", done, err)
	}
	def := koewire.PermissionModeDefault
	got, done, _, err = s3.Import(ctx, Import{PermissionMode: &def})
	if err != nil || !done.PermissionMode || agent(t, got, ClaudeCode).PermissionMode != def {
		t.Fatalf("default mode imported: %+v %v", done, err)
	}
}

func TestForget(t *testing.T) {
	ctx := context.Background()
	c := catalog()
	s, _ := open(t, t.TempDir(), c)
	if _, _, err := s.Update(ctx, Update{SessionAgent: new(gemini), PlanAgent: new(gemini),
		Agents: []AgentUpdate{{ID: gemini, NewSession: new(true)}}}); err != nil {
		t.Fatal(err)
	}
	_ = c.Remove(ctx, gemini)
	changed, err := s.Forget(gemini)
	if err != nil || !changed {
		t.Fatalf("forget: %v %v", changed, err)
	}
	got := s.Settings(ctx)
	if got.SessionAgent != ClaudeCode || got.PlanAgent != ClaudeCode || got.SessionAgentSaved != "" {
		t.Fatalf("defaults back to Claude Code: %+v", got)
	}
	if _, ok := got.Agent(gemini); ok {
		t.Error("removed agent still listed")
	}
	if changed, err := s.Forget(gemini); err != nil || changed {
		t.Errorf("second forget: %v %v", changed, err)
	}
}

func TestCorruptFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, buf := open(t, dir, catalog())
	if got := s.Settings(context.Background()); got.SessionAgent != ClaudeCode || got.CoAuthorship {
		t.Fatalf("defaults after a corrupt file: %+v", got)
	}
	if !strings.Contains(buf.String(), "moved aside") {
		t.Errorf("no log line: %s", buf)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "settings.corrupt-*.json"))
	if len(matches) != 1 {
		t.Errorf("the corrupt file is kept aside: %v", matches)
	}
}

// Co-authorship is off unless the user turned it on: a fresh store, one
// whose choice was reset, and one saved off all tell sessions and plan
// agents to leave it out; only a saved on keeps it, and survives a
// reopen.
func TestCoAuthorshipOffByDefault(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, _ := open(t, dir, catalog())
	check := func(what string, on, saved bool) {
		t.Helper()
		st := s.Settings(ctx)
		if s.CoAuthorship() != on || s.DisableCommitAttribution() == on || st.CoAuthorship != on || st.CoAuthorshipSaved != saved {
			t.Fatalf("%s: co-authorship %v (settings %v, saved %v), want %v (saved %v)", what, s.CoAuthorship(), st.CoAuthorship, st.CoAuthorshipSaved, on, saved)
		}
	}
	check("fresh", false, false)
	update := func(u Update) {
		t.Helper()
		if _, _, err := s.Update(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	on, off := true, false
	update(Update{CoAuthorship: &on})
	check("turned on", true, true)
	s, _ = open(t, dir, catalog())
	check("turned on, reopened", true, true)
	update(Update{CoAuthorship: &off})
	check("turned off", false, true)
	update(Update{Reset: []Field{FieldCoAuthorship}})
	check("reset", false, false)
}

func TestRememberRespectsSettings(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t, t.TempDir(), catalog())
	if _, _, err := s.Update(ctx, Update{PlanAgent: new(codex)}); err != nil {
		t.Fatal(err)
	}
	s.RememberSession(OpenCode)
	if got := s.Settings(ctx); got.SessionAgentSaved != "" {
		t.Fatal("a one-off choice fixed the default")
	}
	s.RememberSession(ClaudeCode)
	if got := s.Settings(ctx); got.SessionAgentSaved != ClaudeCode || got.PlanAgent != codex {
		t.Fatalf("saved defaults: %+v", got)
	}
}

func TestRememberPlanSavesSharedDefault(t *testing.T) {
	c := catalog()
	c.set(ClaudeCode, func(a *provider.AgentInfo) { a.Available = false })
	s, _ := open(t, t.TempDir(), c)
	s.RememberPlan(codex)
	if got := s.Settings(context.Background()); got.PlanAgentSaved != codex || got.SessionAgentSaved != codex {
		t.Fatalf("saved defaults: %+v", got)
	}
}
