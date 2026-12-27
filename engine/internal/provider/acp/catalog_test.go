// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// pathShell is a login shell that reads no profile, so the CLIs are looked
// up in the test's own PATH, a folder of the test's (bin), and installs
// executables there.
type pathShell struct {
	shell, bin string
}

// ownPATH: the CLIs are looked up in the test's PATH only. Not on Windows,
// where the user's PATH is read from the registry, which a test cannot set:
// the CLIs installed on the machine are found there.
var ownPATH = runtime.GOOS != "windows"

func newPathShell(t *testing.T) pathShell {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	shell := filepath.Join(dir, "sh")
	// It drops -l (no profile resets PATH) and runs the rest with sh.
	if err := os.WriteFile(shell, []byte("#!/bin/sh\nshift\nexec /bin/sh \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", strings.Join([]string{bin, "/usr/bin", "/bin"}, string(os.PathListSeparator)))
	return pathShell{shell: shell, bin: bin}
}

// install puts an executable named name in the PATH.
func (s pathShell) install(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func ids(infos []provider.AgentInfo) []string {
	var out []string
	for _, i := range infos {
		out = append(out, i.ID)
	}
	return out
}

// TestCatalogFolderTrust: what each included agent declares of its folder
// trust. Copilot reads its config grant in the interactive CLI.
func TestCatalogFolderTrust(t *testing.T) {
	c, err := NewCatalog(CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]provider.FolderTrustKind{
		"gemini":       provider.FolderTrustArgs,
		"antigravity":  provider.FolderTrustSession,
		"copilot":      provider.FolderTrustConfig,
		"grok":         provider.FolderTrustArgs,
		"qwen":         provider.FolderTrustNotNeeded,
		"goose":        provider.FolderTrustNotNeeded,
		"kimi":         provider.FolderTrustUndocumented,
		"mistral-vibe": provider.FolderTrustUndocumented,
		"cline":        provider.FolderTrustNotNeeded,
		"kiro":         provider.FolderTrustNotNeeded,
		"junie":        provider.FolderTrustArgs,
		"auggie":       provider.FolderTrustNotNeeded,
	}
	for _, e := range included {
		c.mu.Lock()
		ft := c.info(e, "").FolderTrust
		c.mu.Unlock()
		if ft.Kind != want[e.id] {
			t.Errorf("%s: folder trust %q, want %q", e.id, ft.Kind, want[e.id])
		}
		if e.id == "antigravity" && (!ft.TerminalOnly || len(ft.Args) != 0 || e.terminal != "antigravity") {
			t.Fatal(ft)
		}
		if e.id == "copilot" {
			if !ft.File.LineComments || !ft.TerminalOnly || !ft.List || ft.File.DirEnv != "COPILOT_HOME" || ft.File.Dir != ".copilot" || ft.File.Name != "config.json" || !slices.Equal(ft.Path, []string{"trustedFolders"}) {
				t.Fatal(ft)
			}
			continue
		}
		if ft.Kind == provider.FolderTrustConfig || ft.File != (provider.FolderTrustFile{}) || len(ft.Path) > 0 {
			t.Errorf("%s: a file of the agent's is written to trust a folder: %+v", e.id, ft)
		}
	}
}

// The included agents come in order, each with its command, preview and
// limitations, not installed while their CLI is missing; one installed
// later is installed on the next read without anything else, and
// the change is told.
func TestCatalogIncluded(t *testing.T) {
	sh := newPathShell(t)
	var changes atomic.Int32
	c, err := NewCatalog(CatalogOptions{Shell: sh.shell, OnChange: func() { changes.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	list := c.List(t.Context())
	if got := ids(list); !slices.Equal(got, []string{"gemini", "antigravity", "copilot", "grok", "qwen", "goose", "kimi", "mistral-vibe", "cline", "kiro", "junie", "auggie"}) {
		t.Fatalf("included agents %v", got)
	}
	commands := map[string]string{"gemini": "gemini --acp", "antigravity": "agy acp", "copilot": "copilot --acp", "grok": "grok agent stdio", "qwen": "qwen --acp",
		"goose": "goose acp", "kimi": "kimi acp", "mistral-vibe": "vibe-acp", "cline": "cline --acp", "kiro": "kiro-cli acp", "junie": "junie --acp=true", "auggie": "auggie --acp"}
	for _, a := range list {
		if a.Kind != Kind || a.Origin != provider.AgentIncluded || a.Login != provider.AgentLoginUnknown {
			t.Errorf("%s: kind %s origin %s login %s", a.ID, a.Kind, a.Origin, a.Login)
		}
		if ownPATH && (a.Available || a.Unavailable != provider.AgentNotInstalled || a.UnavailableText.Code != texts.CodeAgentNotFound) {
			t.Errorf("%s: installed without its CLI: %+v", a.ID, a)
		}
		if got := strings.Join(append([]string{a.Command}, a.Args...), " "); ownPATH && got != commands[a.ID] {
			t.Errorf("%s: command %q", a.ID, got)
		}
		if command := provider.LoginCommand(a.ID); command == "" || command == commands[a.ID] {
			t.Errorf("%s: missing or non-interactive sign-in command %q", a.ID, command)
		}
		if a.Preview != (a.ID == "grok" || a.ID == "junie" || a.ID == "auggie") {
			t.Errorf("%s: preview %v", a.ID, a.Preview)
		}
		if (a.Limitations.Code != "") != (a.ID == "antigravity" || a.ID == "gemini" || a.ID == "copilot" || a.ID == "grok") {
			t.Errorf("%s: limitations %v", a.ID, a.Limitations)
		}
		// no skills from the engine (nothing is written in the
		// agent's or the project's folders); the procedures go through
		// the `knowledge` tool.
		if a.Skills.Native() {
			t.Errorf("%s: skills %+v", a.ID, a.Skills)
		}
		// Each agent's own modes: TestCatalogModes.
		if a.PermissionModes[0] != koewire.PermissionModeDefault || !slices.Contains(a.PermissionModes, a.DefaultPermissionMode) {
			t.Errorf("%s: modes %v default %s", a.ID, a.PermissionModes, a.DefaultPermissionMode)
		}
	}
	if changes.Load() != 0 {
		t.Errorf("the first read told %d changes", changes.Load())
	}
	if !ownPATH {
		return
	}

	sh.install(t, "gemini")
	sh.install(t, "grok")
	list = c.List(t.Context())
	if !list[0].Available || list[0].Unavailable != "" {
		t.Errorf("gemini installed meanwhile: %+v", list[0])
	}
	if !list[3].Available || list[3].Command != "grok" {
		t.Errorf("grok installed: %+v", list[3])
	}
	if changes.Load() != 1 {
		t.Errorf("%d changes told, want 1", changes.Load())
	}
	if snap := c.Snapshot(); !snap[0].Available || snap[3].Command != "grok" || snap[1].Available {
		t.Errorf("snapshot %+v", snap)
	}
	a, err := c.Agent(t.Context(), "gemini")
	if err != nil || a.Name != "Gemini CLI" || a.Command != "gemini" {
		t.Errorf("gemini's agent: %+v, %v", a, err)
	}
}

// What a session learned of its agent is kept, and told, until it changes.
func TestCatalogReport(t *testing.T) {
	sh := newPathShell(t)
	var changes atomic.Int32
	c, _ := NewCatalog(CatalogOptions{Shell: sh.shell, OnChange: func() { changes.Add(1) }})
	c.Report("gemini", provider.AgentLoginRequired, provider.LoginRequiredText("gemini", "Gemini CLI"))
	c.Report("gemini", provider.AgentLoginRequired, provider.LoginRequiredText("gemini", "Gemini CLI"))
	c.Report("nobody", provider.AgentLoginOK, texts.AgentRemoved("nobody"))
	info, _ := c.Lookup(t.Context(), "gemini")
	if info.Login != provider.AgentLoginRequired || info.LastError.Code != texts.CodeAcpLoginRequired {
		t.Errorf("after login required: %+v", info)
	}
	c.Report("gemini", provider.AgentLoginOK, koewire.Text{})
	if info, _ = c.Lookup(t.Context(), "gemini"); info.Login != provider.AgentLoginOK || info.LastError.Code != "" {
		t.Errorf("after a session started: %+v", info)
	}
	if changes.Load() != 2 {
		t.Errorf("%d changes told, want 2", changes.Load())
	}
}

// The user's agents: added by name and command, kept in a file of their
// own (folder 0700, file 0600) without any environment, read again by a new
// catalogue, removed; what is turned down leaves the file as it was.
func alreadyChecked(context.Context, Agent) error { return nil }

func TestCatalogUserAgents(t *testing.T) {
	sh := newPathShell(t)
	file := filepath.Join(t.TempDir(), "agents", UserAgentsFile)
	var changes atomic.Int32
	opts := CatalogOptions{File: file, Shell: sh.shell, OnChange: func() { changes.Add(1) }}
	c, err := NewCatalog(opts)
	if err != nil {
		t.Fatal(err)
	}
	qwen, err := c.add(t.Context(), "  Qwen Code ", "qwen", []string{"--acp"}, alreadyChecked)
	if err != nil {
		t.Fatal(err)
	}
	if qwen.ID != "user-qwen-code" || qwen.Name != "Qwen Code" || qwen.Origin != provider.AgentFromUser || qwen.Available || qwen.Command != "qwen" {
		t.Errorf("added: %+v", qwen)
	}
	if changes.Load() != 1 {
		t.Errorf("%d changes told, want 1", changes.Load())
	}
	// Its Auto mode is known by its bare command; the same name in another
	// folder is not taken for it.
	if qwen.AutoKind != provider.AutoClassifier {
		t.Errorf("qwen's auto kind %q", qwen.AutoKind)
	}
	other, err := c.add(t.Context(), "Not Qwen", filepath.Join(t.TempDir(), "x", "qwen"), nil, alreadyChecked)
	if err != nil || other.AutoKind != "" {
		t.Errorf("a qwen elsewhere: %+v, %v", other, err)
	}
	if err := c.Remove(t.Context(), other.ID); err != nil {
		t.Fatal(err)
	}
	changes.Store(1)
	// Windows has no POSIX modes: its folders and files take their
	// folder's access list.
	if st, err := os.Stat(file); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", st, err)
	}
	if st, err := os.Stat(filepath.Dir(file)); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Errorf("folder: %v %v", st, err)
	}
	before, _ := os.ReadFile(file)

	for _, tc := range []struct {
		name, command string
		args          []string
		want          error
	}{
		{"", "qwen", nil, provider.ErrAgentNameRequired},
		{"!!!", "qwen", nil, provider.ErrAgentNameRequired},
		{"Kimi", " ", nil, provider.ErrAgentCommandRequired},
		{"qwen code", "qwen", nil, provider.ErrAgentIDTaken},
		{"Some", "npx", []string{"some-acp"}, provider.ErrAgentLauncher},
		{"Some", "/usr/local/bin/uvx", nil, provider.ErrAgentLauncher},
		{"Some", "bunx", nil, provider.ErrAgentLauncher},
		{"Some", "pnpm", []string{"dlx", "x"}, provider.ErrAgentLauncher},
		{"Some", "npm", []string{"exec", "x"}, provider.ErrAgentLauncher},
		{"Some", "yarn", []string{"dlx", "x"}, provider.ErrAgentLauncher},
		{"Some", "claude-agent-acp", nil, provider.ErrAgentAdapter},
		{"Some", "codex-acp", nil, provider.ErrAgentAdapter},
		{"Some", "amp-acp", nil, provider.ErrAgentAdapter},
		{"Some", "/opt/pi-acp", nil, provider.ErrAgentAdapter},
	} {
		_, err := c.Add(t.Context(), tc.name, tc.command, tc.args)
		var ae *provider.AgentError
		if !errors.Is(err, tc.want) || !errors.As(err, &ae) || ae.Text.Code == "" {
			t.Errorf("add %q %q %v: %v, want %v", tc.name, tc.command, tc.args, err, tc.want)
		}
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("the file changed: %s", after)
	}
	if _, err := c.add(t.Context(), "Yarn agent", "yarn", []string{"agent"}, alreadyChecked); err != nil {
		t.Errorf("yarn without dlx: %v", err)
	}

	// A new catalogue reads them; included agents cannot go.
	c2, err := NewCatalog(opts)
	if err != nil {
		t.Fatal(err)
	}
	list := c2.List(t.Context())
	if got := ids(list); !slices.Equal(got, []string{"gemini", "antigravity", "copilot", "grok", "qwen", "goose", "kimi", "mistral-vibe", "cline", "kiro", "junie", "auggie", "user-qwen-code", "user-yarn-agent"}) {
		t.Fatalf("after a restart: %v", got)
	}
	if got := list[4]; got.Command != "qwen" || !slices.Equal(got.Args, []string{"--acp"}) {
		t.Errorf("qwen after a restart: %+v", got)
	}
	if err := c2.Remove(t.Context(), "gemini"); !errors.Is(err, provider.ErrAgentIncluded) {
		t.Errorf("remove gemini: %v", err)
	}
	if err := c2.Remove(t.Context(), "user-nobody"); !errors.Is(err, provider.ErrAgentUnknown) {
		t.Errorf("remove an unknown agent: %v", err)
	}
	if err := c2.Remove(t.Context(), "user-qwen-code"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c2.Lookup(t.Context(), "user-qwen-code"); ok {
		t.Errorf("qwen still there")
	}
	// Its sessions fail to start with the localized «removed» text.
	_, err = c2.Agent(t.Context(), "user-qwen-code")
	var ae *provider.AgentError
	if !errors.As(err, &ae) || ae.Text.Code != texts.CodeAgentRemoved {
		t.Errorf("a removed agent: %v", err)
	}
	c3, _ := NewCatalog(opts)
	if got := ids(c3.List(t.Context())); slices.Contains(got, "user-qwen-code") || !slices.Contains(got, "user-yarn-agent") {
		t.Errorf("after removing and a restart: %v", got)
	}
	if data, _ := os.ReadFile(file); strings.Contains(string(data), "env") {
		t.Errorf("the file keeps an environment: %s", data)
	}
}
