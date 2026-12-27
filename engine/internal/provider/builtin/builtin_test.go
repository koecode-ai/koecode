// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package builtin

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/opencode"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// kinds are the providers' kinds, in order.
func kinds(ps []provider.Provider) []koewire.AgentProvider {
	var out []koewire.AgentProvider
	for _, p := range ps {
		out = append(out, p.Kind())
	}
	return out
}

// cli writes a stand-in CLI named name (fakecli) in a folder of its own
// that prints out, and counts its runs in runs when set, and returns its
// path.
func cli(t *testing.T, name, out, runs string) string {
	t.Helper()
	return fakecli.Write(t, filepath.Join(t.TempDir(), name), fakecli.Spec{Stdout: out, Runs: runs})
}

// loginShell writes a login shell of the test's own that reads no profile
// and counts its runs in runs when set, and returns its path. Windows has
// none: the user's environment is read from the registry, and no program
// runs for it ("").
func loginShell(t *testing.T, runs string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return ""
	}
	count := ""
	if runs != "" {
		count = "echo run >> '" + runs + "'\n"
	}
	exe := filepath.Join(t.TempDir(), "sh")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+count+"shift\nexec /bin/sh \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// openCode2 is a stand-in for OpenCode's CLI that declares
// opencode.MinVersion, as the real one prints it.
func openCode2(t *testing.T) string {
	t.Helper()
	return cli(t, "opencode", "opencode v"+opencode.MinVersion+"\n", "")
}

// The providers come in a fixed order and Claude Code, the default for
// new sessions, is the first, also when the engine starts without its CLI.
func TestProvidersOrder(t *testing.T) {
	for _, claude := range []claudecode.Options{{}, {Executable: filepath.Join(t.TempDir(), "claude")}} {
		for range 5 {
			ps := Providers(Options{ClaudeCode: claude})
			if len(ps) == 0 || ps[0].Kind() != koewire.AgentProviderClaudeCode {
				t.Fatalf("providers %v: Claude Code is not the first", ps)
			}
			seen := map[koewire.AgentProvider]bool{}
			for _, p := range ps {
				if seen[p.Kind()] {
					t.Fatalf("provider %s twice", p.Kind())
				}
				seen[p.Kind()] = true
			}
		}
	}
}

// The engine runs Claude Code whatever CLI it found when it started, and
// its catalogue describes it again on each read: without a CLI it is the
// first provider and is not offered; once the CLI is one the engine runs,
// the next read of the entry or of the whole catalogue offers it and tells
// the catalogue changed, once, and the same when the CLI goes. Snapshot
// reads nothing. OpenCode, which the engine did not find, is not run, and
// stays as it was described at the start.
func TestClaudeCodeIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	// A login shell that reads no profile, and a PATH with no agent.
	shell := loginShell(t, "")
	fakecli.Build(t) // with go on PATH, before the test's PATH
	t.Setenv("PATH", "/usr/bin:/bin")
	claude, oc := filepath.Join(dir, testbin.ExeName("claude")), filepath.Join(dir, testbin.ExeName("opencode"))
	changes := 0
	e, err := New(Options{
		ClaudeCode: claudecode.Options{Executable: claude, Shell: "/bin/sh", Home: t.TempDir(), Logger: slog.New(slog.DiscardHandler)},
		OpenCode:   opencode.Options{Executable: oc},
		Codex:      codex.Options{Executable: filepath.Join(dir, "codex")},
		Catalog:    CatalogOptions{File: filepath.Join(dir, UserAgentsFile), Shell: shell, OnChange: func() { changes++ }},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(e.Providers); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderAcp}) {
		t.Fatalf("providers without any CLI: %v", got)
	}
	entry := func(infos []provider.AgentInfo, id string) provider.AgentInfo {
		t.Helper()
		i := slices.IndexFunc(infos, func(a provider.AgentInfo) bool { return a.ID == id })
		if i < 0 {
			t.Fatalf("no %s in the catalogue", id)
		}
		return infos[i]
	}
	check := func(what string, info provider.AgentInfo, available bool, wantChanges int) {
		t.Helper()
		if info.Available != available || (info.Unavailable == "") != available {
			t.Fatalf("%s: available %v (%q), want %v", what, info.Available, info.Unavailable, available)
		}
		if changes != wantChanges {
			t.Fatalf("%s: %d changes told, want %d", what, changes, wantChanges)
		}
	}
	ctx := t.Context()
	check("at the start", entry(e.Catalog.Snapshot(), "claude_code"), false, 0)

	for _, exe := range []string{claude, oc} {
		fakecli.Write(t, exe, fakecli.Spec{Stdout: claudecode.MinVersion.String() + " (Claude Code)\n"})
	}
	check("a snapshot with the CLI", entry(e.Catalog.Snapshot(), "claude_code"), false, 0)
	info, ok := e.Catalog.Lookup(ctx, "claude_code")
	check("looked up with the CLI", info, ok, 1)
	list := e.Catalog.List(ctx)
	check("listed with the CLI", entry(list, "claude_code"), true, 1)
	check("OpenCode, installed after the start", entry(list, "opencode"), false, 1)

	if err := os.Remove(claude); err != nil {
		t.Fatal(err)
	}
	check("a snapshot without the CLI", entry(e.Catalog.Snapshot(), "claude_code"), true, 1)
	check("listed without the CLI", entry(e.Catalog.List(ctx), "claude_code"), false, 2)
	info, _ = e.Catalog.Lookup(ctx, "claude_code")
	check("looked up without the CLI", info, false, 2)
}

// A read that only wants an agent's name (provider.AgentName: the texts of
// messages, holds and errors) starts no program, neither the login shell
// nor the CLI, with no Claude Code installed and with one whose version
// cannot be read; a read of the entry still sees the CLI as it is now.
func TestAgentNameStartsNoProgram(t *testing.T) {
	fakecli.Build(t) // with go on PATH, before the test's PATH
	t.Setenv("PATH", "/usr/bin:/bin")
	lines := func(file string) int {
		data, _ := os.ReadFile(file)
		return strings.Count(string(data), "run\n")
	}
	for _, c := range []struct {
		name string
		// cli writes the stand-in CLI that counts its runs in runs, and
		// gives Options.Executable.
		cli func(t *testing.T, runs string) string
	}{
		{"no CLI", func(*testing.T, string) string { return "koe-claude-not-installed" }},
		{"no version", func(t *testing.T, runs string) string {
			return cli(t, "claude", "claude, some build\n", runs)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			shellRuns, cliRuns := filepath.Join(dir, "shell-runs"), filepath.Join(dir, "cli-runs")
			// A login shell of the test's own, which counts its runs and
			// reads no profile.
			shell := loginShell(t, shellRuns)
			e, err := New(Options{
				ClaudeCode: claudecode.Options{Executable: c.cli(t, cliRuns), Shell: shell, Home: t.TempDir(), Logger: slog.New(slog.DiscardHandler)},
				OpenCode:   opencode.Options{Executable: filepath.Join(dir, "opencode")},
				Codex:      codex.Options{Executable: filepath.Join(dir, "codex")},
				Catalog:    CatalogOptions{File: filepath.Join(dir, UserAgentsFile), Shell: shell},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			shells, clis := lines(shellRuns), lines(cliRuns)
			if shell != "" && shells == 0 {
				t.Fatal("the engine's start read no environment")
			}
			for range 3 {
				if name := provider.AgentName(ctx, e.Catalog, "claude_code"); name != "Claude Code" {
					t.Fatalf("AgentName = %q", name)
				}
			}
			if s, c := lines(shellRuns)-shells, lines(cliRuns)-clis; s != 0 || c != 0 {
				t.Fatalf("reading the name started %d shells and %d CLIs", s, c)
			}
			if name := provider.AgentName(ctx, e.Catalog, "no-such-agent"); name != "no-such-agent" {
				t.Fatalf("AgentName of an unknown agent = %q", name)
			}
			// The reads that matter still look: the entry is read again.
			if info, ok := e.Catalog.Lookup(ctx, "claude_code"); !ok || info.Available {
				t.Fatalf("looked up: %+v, %v", info, ok)
			}
			// It shows where a program runs for it: the login shell, or
			// the CLI that is there (Windows runs neither for no CLI).
			if shellsRun, clisRun := lines(shellRuns)-shells, lines(cliRuns)-clis; (shell != "" || c.name != "no CLI") && shellsRun == 0 && clisRun == 0 {
				t.Fatal("a read of the entry started neither the shell nor the CLI")
			}
		})
	}
}

// OpenCode is offered only when its CLI is found and declares
// opencode.MinVersion or newer: the engine then runs, and announces,
// OpenCode sessions. An OpenCode 1 is not offered.
func TestOpenCodeOnlyWhenFound(t *testing.T) {
	// Without Codex, which may be installed where the tests run.
	noCodex := codex.Options{Executable: filepath.Join(t.TempDir(), "codex")}
	missing := Providers(Options{OpenCode: opencode.Options{Executable: filepath.Join(t.TempDir(), "opencode")}, Codex: noCodex})
	if got := kinds(missing); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderAcp}) {
		t.Errorf("without the CLI: %v", got)
	}
	old := cli(t, "opencode", "1.19.5\n", "")
	if got := kinds(Providers(Options{OpenCode: opencode.Options{Executable: old}, Codex: noCodex})); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderAcp}) {
		t.Errorf("with OpenCode 1: %v", got)
	}
	found := Providers(Options{OpenCode: opencode.Options{Executable: openCode2(t)}, Codex: noCodex})
	if got := kinds(found); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderOpencode, koewire.AgentProviderAcp}) {
		t.Errorf("with the CLI: %v", got)
	}
}

// Codex is offered only with a CLI of codex.MinVersion or newer, and after
// OpenCode: a missing one is not offered, an older one is not offered and
// leaves a line in the log with the version found and the minimum.
func TestCodexOnlyWhenRecentEnough(t *testing.T) {
	noOpenCode := opencode.Options{Executable: filepath.Join(t.TempDir(), "opencode")}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))

	missing := Providers(Options{OpenCode: noOpenCode, Codex: codex.Options{Executable: filepath.Join(t.TempDir(), "codex"), Logger: logger}})
	if got := kinds(missing); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderAcp}) {
		t.Errorf("without the CLI: %v", got)
	}

	old := cli(t, "codex", "codex-cli 0.160.0\n", "")
	if got := kinds(Providers(Options{OpenCode: noOpenCode, Codex: codex.Options{Executable: old, Logger: logger}})); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderAcp}) {
		t.Errorf("with an old CLI: %v", got)
	}
	if line := logs.String(); !strings.Contains(line, "found=0.160.0") || !strings.Contains(line, "minimum="+codex.MinVersion) {
		t.Errorf("no log line naming the old version and the minimum: %q", line)
	}

	recent := cli(t, "codex", "codex-cli "+codex.MinVersion+"\n", "")
	if got := kinds(Providers(Options{OpenCode: noOpenCode, Codex: codex.Options{Executable: recent, Logger: logger}})); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderCodex, koewire.AgentProviderAcp}) {
		t.Errorf("with a recent CLI: %v", got)
	}
	both := Providers(Options{OpenCode: opencode.Options{Executable: openCode2(t)}, Codex: codex.Options{Executable: recent, Logger: logger}})
	if got := kinds(both); !slices.Equal(got, []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderCodex, koewire.AgentProviderOpencode, koewire.AgentProviderAcp}) {
		t.Errorf("with both CLIs: %v", got)
	}
}

// Every built-in agent describes itself (ACP's is the provider of every
// ACP agent, always available), available or not: its kind, its
// name, its capabilities, its permission modes, the default one and its
// Auto kind, its models, whether it runs plan agents (all of them do) and
// its CLI's version.
func TestAgentsDescribe(t *testing.T) {
	all := []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModeAcceptEdits, koewire.PermissionModeAutoMode, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions}
	codexModes := []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeAutoMode, koewire.PermissionModeBypassPermissions}
	openCodeModes := []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions}
	// A stand-in for each CLI: the test does not depend on what is
	// installed where it runs.
	claude := cli(t, "claude", claudecode.MinVersion.String()+" (Claude Code)\n", "")
	opts := Options{
		ClaudeCode: claudecode.Options{Executable: claude},
		OpenCode:   opencode.Options{Executable: openCode2(t)},
		Codex:      codex.Options{Executable: cli(t, "codex", "codex-cli "+codex.MinVersion+"\n", "")},
	}
	agents := Agents(opts)
	want := []struct {
		kind       koewire.AgentProvider
		name       string
		models     bool
		unattended bool
		modes      []koewire.PermissionMode
		def        koewire.PermissionMode
		auto       provider.AutoKind
		version    string
	}{
		// New sessions take an agent's Auto, else bypassPermissions, while
		// the user saved no default.
		{koewire.AgentProviderClaudeCode, "Claude Code", true, true, all, koewire.PermissionModeAutoMode, provider.AutoClassifier, claudecode.MinVersion.String()},
		{koewire.AgentProviderCodex, "Codex", false, true, codexModes, koewire.PermissionModeAutoMode, provider.AutoClassifier, codex.MinVersion},
		{koewire.AgentProviderOpencode, "OpenCode", false, true, openCodeModes, koewire.PermissionModeBypassPermissions, "", opencode.MinVersion},
		// Each ACP agent's modes and Auto kind are its catalogue entry's.
		{koewire.AgentProviderAcp, "ACP", false, true, all, koewire.PermissionModeAutoMode, "", ""},
	}
	if len(agents) != len(want) {
		t.Fatalf("%d agents, want %d", len(agents), len(want))
	}
	for i, w := range want {
		info := agents[i].Describe(t.Context())
		if info.Kind != w.kind || info.Kind != agents[i].Kind() || info.Name != w.name {
			t.Errorf("agent %d: %s %q, want %s %q", i, info.Kind, info.Name, w.kind, w.name)
		}
		if !info.Available || info.Unavailable != "" || info.UnavailableText.Code != "" {
			t.Errorf("%s: not available: %q %v", w.name, info.Unavailable, info.UnavailableText)
		}
		// Read again, it is the same: the version is kept with the check.
		if again := agents[i].Describe(t.Context()); info.Version != w.version || again.Version != w.version {
			t.Errorf("%s: version %q, then %q, want %q", w.name, info.Version, again.Version, w.version)
		}
		if !slices.Equal(info.Capabilities, agents[i].Capabilities()) {
			t.Errorf("%s: capabilities %v, provider's %v", w.name, info.Capabilities, agents[i].Capabilities())
		}
		if !slices.Equal(info.PermissionModes, w.modes) || info.DefaultPermissionMode != w.def || info.AutoKind != w.auto {
			t.Errorf("%s: permission modes %v, default %q, auto %q", w.name, info.PermissionModes, info.DefaultPermissionMode, info.AutoKind)
		}
		if !info.ModelChoice || (info.Models != nil) != w.models {
			t.Errorf("%s: model choice %v, models %v", w.name, info.ModelChoice, info.Models)
		}
		if info.Unattended != w.unattended {
			t.Errorf("%s: unattended %v", w.name, info.Unattended)
		}
	}
	// Claude Code's models are its catalog's.
	cat := NewModelCatalog(ModelCatalogOptions{})
	cc := Agents(Options{ClaudeCode: claudecode.Options{Executable: claude, Models: cat}})[0].Describe(t.Context())
	var got []string
	for _, m := range cc.Models {
		got = append(got, m.ID+"="+m.Name)
	}
	var fromCatalog []string
	for _, m := range cat.Models() {
		fromCatalog = append(fromCatalog, m.Value+"="+m.DisplayName)
	}
	if len(got) == 0 || !slices.Equal(got, fromCatalog) {
		t.Errorf("Claude Code's models %v, catalog's %v", got, fromCatalog)
	}
}

// An agent that cannot run says why: a CLI not found, a Codex too old,
// each with the text a session's start fails with. The version of the old
// one is told all the same.
func TestAgentsUnavailable(t *testing.T) {
	agents := Agents(Options{
		OpenCode: opencode.Options{Executable: filepath.Join(t.TempDir(), "opencode")},
		Codex:    codex.Options{Executable: cli(t, "codex", "codex-cli 0.160.0\n", ""), Logger: slog.New(slog.DiscardHandler)},
	})
	cx, oc := agents[1].Describe(t.Context()), agents[2].Describe(t.Context())
	if oc.Available || oc.Unavailable != provider.AgentNotInstalled || oc.UnavailableText.Code != texts.CodeAgentNotFound {
		t.Errorf("OpenCode without its CLI: %+v", oc)
	}
	if cx.Available || cx.Unavailable != provider.AgentTooOld || cx.UnavailableText.Code != texts.CodeAgentVersionTooOld || cx.Version != "0.160.0" {
		t.Errorf("an old Codex: %+v", cx)
	}
	missing := Agents(Options{Codex: codex.Options{Executable: filepath.Join(t.TempDir(), "codex")}})[1].Describe(t.Context())
	if missing.Available || missing.Unavailable != provider.AgentNotInstalled || missing.UnavailableText.Code != texts.CodeAgentNotFound || missing.Version != "" {
		t.Errorf("Codex without its CLI: %+v", missing)
	}
}

// Every agent whose provider runs here has an executor of plan agents. A
// job that names no kind has none: whoever launches it resolved its agent
// first (the plans' default agent), so the executors choose no agent of
// their own. A built-in agent not installed is an error naming it and
// saying so; an unknown kind names itself. Without a process host only
// Claude Code's executor is there.
func TestPrintRunners(t *testing.T) {
	spawner := func(string) (provider.Spawner, error) { return nil, errors.New("no host in this test") }
	opts := Options{OpenCode: opencode.Options{Executable: openCode2(t)}}
	eng, err := New(opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	runners := NewPrintRunners(PrintOptions{Providers: eng.Providers, Catalog: eng.Catalog, Spawner: spawner})
	if r, err := runners.For(""); r != nil || !errors.Is(err, provider.ErrNoPrintRunner) {
		t.Errorf("a job with no kind: %v, %v", r, err)
	}
	def, err := runners.For(koewire.AgentProviderClaudeCode)
	if err != nil || def == nil {
		t.Fatalf("Claude Code: %v, %v", def, err)
	}
	for _, kind := range []koewire.AgentProvider{koewire.AgentProviderOpencode, koewire.AgentProviderAcp} {
		if r, err := runners.For(kind); r == nil || err != nil || r == def {
			t.Errorf("%s: %v, %v", kind, r, err)
		}
	}
	// Codex is not installed in this test (codex.Options without a CLI found
	// by a shell that has none is not guaranteed): when it is not among the
	// providers, its error names it and says it is not installed.
	if !slices.ContainsFunc(eng.Providers, func(p provider.Provider) bool { return p.Kind() == koewire.AgentProviderCodex }) {
		_, err := runners.For(koewire.AgentProviderCodex)
		if !errors.Is(err, provider.ErrAgentNotInstalled) || !strings.Contains(err.Error(), "Codex") {
			t.Errorf("Codex not installed: %v", err)
		}
	}
	if _, err := runners.For("some-agent"); !errors.Is(err, provider.ErrNoPrintRunner) || !strings.Contains(err.Error(), "some-agent") {
		t.Errorf("an unknown agent: %v", err)
	}
	// An ACP job whose agent left the catalogue, or a native one's launch
	// on an engine whose agent went away, fails before anything starts,
	// naming the agent; the job spends nothing.
	acpRunner, _ := runners.For(koewire.AgentProviderAcp)
	err = acpRunner.Launch(provider.PrintJob{ID: "j1", Agent: "user-gone"}, func(provider.PrintExit) { t.Error("onExit of a job that never started") })
	if !errors.Is(err, provider.ErrAgentUnknown) || !strings.Contains(err.Error(), "user-gone") {
		t.Errorf("an ACP agent not in the catalogue: %v", err)
	}
	// Without a host only Claude Code runs plan agents.
	only := NewPrintRunners(PrintOptions{})
	if _, err := only.For(koewire.AgentProviderOpencode); !errors.Is(err, provider.ErrNoPrintRunner) || !strings.Contains(err.Error(), "OpenCode") {
		t.Errorf("OpenCode without a host: %v", err)
	}
}
