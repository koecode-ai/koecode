// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package foldertrust_test

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/foldertrust"
	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// env is a home, a state folder and a granter over them, whose writes
// are recorded (the writer itself, mcpconfig.Writer, has its own tests).
type env struct {
	home, state string
	vars        map[string]string
	store       *foldertrust.Store
	g           *foldertrust.Granter
	w           *writes
}

// write is one write the granter asked for: a value at a key, or (list) an
// entry of a list.
type write struct {
	file  string
	path  []string
	value any
	list  bool
}

// writes records the granter's writes (foldertrust.ConfigWriter).
type writes struct{ all []write }

func (w *writes) SetValue(file string, path []string, value any) error {
	w.all = append(w.all, write{file: file, path: path, value: value})
	return nil
}

func (w *writes) AddToList(file string, path []string, item string, lineComments bool) error {
	w.all = append(w.all, write{file: file, path: path, value: item, list: true})
	return nil
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := realDir(t)
	e := &env{home: filepath.Join(root, "home"), state: filepath.Join(root, "state"), vars: map[string]string{}, w: &writes{}}
	mustMkdir(t, e.home)
	var err error
	if e.store, err = foldertrust.Open(e.state); err != nil {
		t.Fatal(err)
	}
	e.g = &foldertrust.Granter{
		Store:  e.store,
		Writer: e.w,
		Home:   e.home,
		Getenv: func(k string) string { return e.vars[k] },
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return e
}

// folder is a new folder under the home.
func (e *env) folder(t *testing.T, rel string) string {
	t.Helper()
	dir := filepath.Join(e.home, filepath.FromSlash(rel))
	mustMkdir(t, dir)
	return dir
}

func (e *env) trust(t *testing.T, folder string, trusted bool) {
	t.Helper()
	if err := e.store.Set(folder, trusted, foldertrust.ByUser); err != nil {
		t.Fatal(err)
	}
}

// realDir is a temporary folder with its symlinks resolved (macOS's /var
// is /private/var), as the keys the engine writes are.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

// claudeKey is folder as Claude Code spells it in projects: with forward
// slashes, which on Windows is not the folder's own path (measured on CLI
// 2.1.346: an entry with backslashes is not read).
func claudeKey(folder string) string {
	return strings.ReplaceAll(folder, `\`, "/")
}

// agent is an agent of the catalogue with the declaration t.
func agent(id string, t provider.FolderTrust) provider.AgentInfo {
	return provider.AgentInfo{ID: id, FolderTrust: t}
}

// TestDecisionKept: the user's decision is kept across restarts of the
// engine, covers the folders inside the one decided, and a decision on an
// inner folder wins; a folder is its resolved path.
func TestDecisionKept(t *testing.T) {
	e := newEnv(t)
	repo := e.folder(t, "Projects/web")
	inner := e.folder(t, "Projects/web/docs")
	if got := e.store.Decision(repo); got != koewire.FolderTrustDecisionUndecided {
		t.Fatalf("new folder %q", got)
	}
	e.trust(t, repo, true)
	e.trust(t, inner, false)
	link := filepath.Join(e.home, "web-link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	reopened, err := foldertrust.Open(e.state)
	if err != nil {
		t.Fatal(err)
	}
	for folder, want := range map[string]koewire.FolderTrustDecision{
		repo:                         koewire.FolderTrustDecisionTrusted,
		link:                         koewire.FolderTrustDecisionTrusted,
		filepath.Join(repo, "src"):   koewire.FolderTrustDecisionTrusted,
		inner:                        koewire.FolderTrustDecisionDeclined,
		filepath.Join(inner, "api"):  koewire.FolderTrustDecisionDeclined,
		filepath.Join(e.home, "tmp"): koewire.FolderTrustDecisionUndecided,
	} {
		if got := reopened.Decision(folder); got != want {
			t.Errorf("%s: %q, want %q", folder, got, want)
		}
	}
	if err := e.store.Set("relative/path", true, foldertrust.ByUser); err == nil {
		t.Error("a relative folder was kept")
	}
}

// TestDecisionOnAFolderNotCreatedYet: the decision on a new project's
// folder, made before the folder exists (the app asks before
// project.create), under a linked folder (macOS's /tmp, Fedora Atomic's
// /home → /var/home), is found once the folder exists, by its resolved
// path as the session's folder is, and by the linked one.
func TestDecisionOnAFolderNotCreatedYet(t *testing.T) {
	e := newEnv(t)
	target := e.folder(t, "var/home")
	link := filepath.Join(e.home, "home")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	project := filepath.Join(link, "ana", "Projects", "nuevo")
	e.trust(t, project, true)
	mustMkdir(t, project)
	for _, folder := range []string{project, filepath.Join(target, "ana", "Projects", "nuevo"), folderkey.Resolved(project)} {
		if got := e.store.Decision(folder); got != koewire.FolderTrustDecisionTrusted {
			t.Errorf("%s: %q, want trusted", folder, got)
		}
	}
	if got := e.store.Decision(filepath.Join(target, "ana")); got != koewire.FolderTrustDecisionUndecided {
		t.Errorf("the folder above: %q, want undecided", got)
	}
}

// TestConfigValueGrant: Claude Code's grant, a value at a key of its JSON
// file that names the folder by its git repository's root (not the
// subfolder), in ~/.claude.json or under CLAUDE_CONFIG_DIR.
func TestConfigValueGrant(t *testing.T) {
	e := newEnv(t)
	repo := e.folder(t, "Projects/web")
	mustMkdir(t, filepath.Join(repo, ".git"))
	sub := e.folder(t, "Projects/web/app")
	e.trust(t, repo, true)
	claude := agent("claude_code", claudecode.FolderTrust)
	if args, _ := e.g.Grant(claude, sub, false); args != nil {
		t.Fatalf("args %v", args)
	}
	dir := filepath.Join(e.home, "claude-config")
	e.vars["CLAUDE_CONFIG_DIR"] = dir
	e.g.Grant(claude, sub, false)
	path := []string{"projects", claudeKey(repo), "hasTrustDialogAccepted"}
	want := []write{
		{file: filepath.Join(e.home, ".claude.json"), path: path, value: true},
		{file: filepath.Join(dir, ".claude.json"), path: path, value: true},
	}
	if !reflect.DeepEqual(e.w.all, want) {
		t.Fatalf("writes %+v, want %+v", e.w.all, want)
	}
	// The same key as the engine reads Claude Code's MCP servers by.
	if got := folderkey.ClaudeProject(sub); got != claudeKey(repo) {
		t.Errorf("folderkey.ClaudeProject = %q, want %q", got, claudeKey(repo))
	}
}

// TestGrantReadsTheHome: a granter without Home writes under the engine's
// home as it is at the grant, not as it was when the engine started, as
// Koe's folder is found: a home set later (a test's) is the one written
// in, and its own home folder is never granted.
func TestGrantReadsTheHome(t *testing.T) {
	e := newEnv(t)
	e.g.Home = ""
	later := filepath.Join(e.home, "later")
	testutil.SetHome(t, later)
	repo := e.folder(t, "Projects/web")
	e.trust(t, repo, true)
	e.trust(t, later, true)
	claude := agent("claude_code", claudecode.FolderTrust)
	e.g.Grant(claude, repo, false)
	e.g.Grant(claude, later, false)
	want := []write{{file: filepath.Join(later, ".claude.json"), path: []string{"projects", claudeKey(repo), "hasTrustDialogAccepted"}, value: true}}
	if !reflect.DeepEqual(e.w.all, want) {
		t.Fatalf("writes %+v, want %+v", e.w.all, want)
	}
}

// TestConfigListGrant: a grant that adds the folder to a list of a JSON
// file, under the home or the folder its variable names.
func TestConfigListGrant(t *testing.T) {
	e := newEnv(t)
	folder := e.folder(t, "Projects/api")
	copilot := agent("copilot", provider.FolderTrust{Kind: provider.FolderTrustConfig,
		File: provider.FolderTrustFile{DirEnv: "COPILOT_HOME", Dir: ".copilot", Name: "config.json"},
		Path: []string{"trustedFolders"}, List: true})
	e.trust(t, folder, true)
	e.g.Grant(copilot, folder, false)
	e.vars["COPILOT_HOME"] = filepath.Join(e.home, "engine")
	copilot.FolderTrust.File.Dir = filepath.Join(e.home, "copilot")
	e.g.Grant(copilot, folder, false)
	want := []write{
		{file: filepath.Join(e.home, ".copilot", "config.json"), path: []string{"trustedFolders"}, value: folder, list: true},
		{file: filepath.Join(e.home, "copilot", "config.json"), path: []string{"trustedFolders"}, value: folder, list: true},
	}
	if !reflect.DeepEqual(e.w.all, want) {
		t.Fatalf("writes %+v, want %+v", e.w.all, want)
	}
}

// TestArgsGrant: a launch-option grant gives its options and writes
// nothing.
func TestArgsGrant(t *testing.T) {
	e := newEnv(t)
	folder := e.folder(t, "Projects/api")
	grok := agent("grok", provider.FolderTrust{Kind: provider.FolderTrustArgs, Args: []string{"--trust"}})
	if args, _ := e.g.Grant(grok, folder, false); args != nil {
		t.Fatalf("undecided: args %v", args)
	}
	e.trust(t, folder, true)
	if args, _ := e.g.Grant(grok, folder, false); !slices.Equal(args, []string{"--trust"}) {
		t.Fatalf("args %v", args)
	}
	if len(e.w.all) != 0 {
		t.Errorf("writes %+v", e.w.all)
	}
}

// TestNothingToGrant: an agent that needs no grant, one whose maker
// documents none and one the user added get nothing, the folder trusted or
// not.
func TestNothingToGrant(t *testing.T) {
	e := newEnv(t)
	folder := e.folder(t, "Projects/api")
	e.trust(t, folder, true)
	for _, a := range []provider.AgentInfo{
		agent("codex", codex.FolderTrust),
		agent("opencode", opencode.FolderTrust),
		agent("kimi", provider.FolderTrust{Kind: provider.FolderTrustUndocumented}),
		agent("user-qwen", provider.FolderTrust{}),
	} {
		if args, _ := e.g.Grant(a, folder, false); args != nil {
			t.Errorf("%s: args %v", a.ID, args)
		}
	}
	if len(e.w.all) != 0 {
		t.Errorf("writes %+v", e.w.all)
	}
}

// TestNoGrantWithoutTrust: nothing is granted to a folder the user did not
// trust (undecided or declined), nor to the home folder, whose trust would
// cover all the user's folders.
func TestNoGrantWithoutTrust(t *testing.T) {
	e := newEnv(t)
	undecided := e.folder(t, "Projects/a")
	declined := e.folder(t, "Projects/b")
	claude := agent("claude_code", claudecode.FolderTrust)
	gemini := agent("gemini", provider.FolderTrust{Kind: provider.FolderTrustArgs, Args: []string{"--skip-trust"}})
	grant := func(folder string) {
		t.Helper()
		if args, _ := e.g.Grant(gemini, folder, false); args != nil {
			t.Errorf("%s: args %v", folder, args)
		}
		e.g.Grant(claude, folder, false)
	}
	grant(undecided)
	e.trust(t, declined, false)
	grant(declined)
	e.trust(t, e.home, true)
	grant(e.home)
	if len(e.w.all) != 0 {
		t.Errorf("writes %+v", e.w.all)
	}
}

// TestKoeFolder: the engine trusts Koe's folder itself when it is not in a
// git repository, and grants it; inside one it waits for the user, and a
// «no» of the user's stays.
func TestKoeFolder(t *testing.T) {
	e := newEnv(t)
	gemini := agent("gemini", provider.FolderTrust{Kind: provider.FolderTrustArgs, Args: []string{"--skip-trust"}})
	koe := e.folder(t, "KoeCode/Koe")
	if args, _ := e.g.Grant(gemini, koe, true); !slices.Equal(args, []string{"--skip-trust"}) {
		t.Fatalf("Koe's folder: args %v", args)
	}
	if got := e.store.Decision(koe); got != koewire.FolderTrustDecisionTrusted {
		t.Fatalf("Koe's folder %q", got)
	}
	repo := e.folder(t, "repo")
	mustMkdir(t, filepath.Join(repo, ".git"))
	inRepo := e.folder(t, "repo/koe")
	for _, folder := range []string{repo, inRepo} {
		if args, _ := e.g.Grant(gemini, folder, true); args != nil || e.store.Decision(folder) != koewire.FolderTrustDecisionUndecided {
			t.Errorf("%s in a repository: args %v, %q", folder, args, e.store.Decision(folder))
		}
	}
	declined := e.folder(t, "Koe2")
	e.trust(t, declined, false)
	if args, _ := e.g.Grant(gemini, declined, true); args != nil || e.store.Decision(declined) != koewire.FolderTrustDecisionDeclined {
		t.Errorf("declined Koe folder: args %v, %q", args, e.store.Decision(declined))
	}
}

// TestNewAgentNeedsNoCode: an agent the engine does not know by name gets
// its grant from its declaration alone, of either kind: a value at a key
// that names the folder, in a file of its own under a variable's folder,
// and launch options.
func TestNewAgentNeedsNoCode(t *testing.T) {
	e := newEnv(t)
	folder := e.folder(t, "Projects/new")
	e.trust(t, folder, true)
	dir := filepath.Join(e.home, "agent-home")
	e.vars["NEWAGENT_HOME"] = dir
	config := agent("newagent", provider.FolderTrust{Kind: provider.FolderTrustConfig,
		File:  provider.FolderTrustFile{DirEnv: "NEWAGENT_HOME", Dir: ".newagent", Name: "trust.json"},
		Path:  []string{"workspaces", provider.FolderTrustFolder, "trust"},
		Value: "full"})
	if args, _ := e.g.Grant(config, folder, false); args != nil {
		t.Fatalf("args %v", args)
	}
	want := []write{{file: filepath.Join(dir, "trust.json"), path: []string{"workspaces", folder, "trust"}, value: "full"}}
	if !reflect.DeepEqual(e.w.all, want) {
		t.Fatalf("writes %+v, want %+v", e.w.all, want)
	}
	args := agent("newagent2", provider.FolderTrust{Kind: provider.FolderTrustArgs, Args: []string{"--trust-workspace", "yes"}})
	if got, _ := e.g.Grant(args, folder, false); !slices.Equal(got, []string{"--trust-workspace", "yes"}) {
		t.Fatalf("args %v", got)
	}
}

// TestMethods: only the engine's own computer reads and keeps a folder's
// trust; never a device nor an agent's session.
func TestMethods(t *testing.T) {
	e := newEnv(t)
	folder := e.folder(t, "Projects/web")
	reg := rpc.NewRegistry(slog.New(slog.NewTextHandler(io.Discard, nil)))
	foldertrust.Register(reg, e.store)
	call := func(role rpc.Role, r *koewire.RPC) *koewire.RPCResult {
		return rpctest.Dispatch(t, reg, rpctest.Principal(role), r)
	}
	set := koewire.RPCFolderTrustSet.NewCall("set", &koewire.FolderTrustSetParams{Path: folder, Trusted: true})
	status := koewire.RPCFolderTrustStatus.NewCall("status", &koewire.FolderTrustStatusParams{Path: folder})
	for _, role := range []rpc.Role{rpc.RoleDevice, rpc.RoleSession} {
		for _, r := range []*koewire.RPC{set, status} {
			if res := call(role, r); res.Error == nil {
				t.Errorf("%s ran %s", role, r.Method)
			}
		}
	}
	if e.store.Decision(folder) != koewire.FolderTrustDecisionUndecided {
		t.Fatal("a refused call kept a decision")
	}
	for _, role := range []rpc.Role{rpc.RoleCLI, rpc.RoleDesktopApp, rpc.RoleMacApp} {
		if got := rpctest.Decode[koewire.FolderTrustStatusResult](t, call(role, status)); got.Decision != koewire.FolderTrustDecisionUndecided {
			t.Fatalf("%s: status %q", role, got.Decision)
		}
	}
	if got := rpctest.Decode[koewire.FolderTrustSetResult](t, call(rpc.RoleDesktopApp, set)); got.Decision != koewire.FolderTrustDecisionTrusted {
		t.Fatalf("set %q", got.Decision)
	}
	if got := rpctest.Decode[koewire.FolderTrustStatusResult](t, call(rpc.RoleMacApp, status)); got.Decision != koewire.FolderTrustDecisionTrusted {
		t.Fatalf("status after set %q", got.Decision)
	}
	decline := koewire.RPCFolderTrustSet.NewCall("no", &koewire.FolderTrustSetParams{Path: folder, Trusted: false})
	if got := rpctest.Decode[koewire.FolderTrustSetResult](t, call(rpc.RoleCLI, decline)); got.Decision != koewire.FolderTrustDecisionDeclined {
		t.Fatalf("declined %q", got.Decision)
	}
	bad := koewire.RPCFolderTrustSet.NewCall("bad", &koewire.FolderTrustSetParams{Path: "web", Trusted: true})
	if res := call(rpc.RoleCLI, bad); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("relative path: %+v", res.Error)
	}
}

func TestSessionGrant(t *testing.T) {
	e := newEnv(t)
	folder := e.folder(t, "Projects/api")
	a := agent("agy", provider.FolderTrust{Kind: provider.FolderTrustSession, TerminalOnly: true})
	if _, err := e.g.Grant(a, folder, false); err != provider.ErrFolderUntrusted {
		t.Fatal("granted before trust")
	}
	e.trust(t, folder, true)
	args, err := e.g.Grant(a, folder, false)
	if err != nil || len(args) != 0 || len(e.w.all) != 0 {
		t.Fatal(err, args, e.w.all)
	}
}

type registry struct {
	projects []koewire.Project
	sessions []koewire.Session
}

func (r registry) Projects() []koewire.Project { return r.projects }
func (r registry) Sessions() []koewire.Session { return r.sessions }

func TestMigrateProjects(t *testing.T) {
	e := newEnv(t)
	root := e.folder(t, "project")
	inner := e.folder(t, "project/private")
	refused := e.folder(t, "declined")
	legacy := e.folder(t, "legacy")
	other := e.folder(t, "other")
	e.trust(t, inner, false)
	e.trust(t, refused, false)
	parent := filepath.Dir(e.home)
	disk := filepath.VolumeName(parent) + string(filepath.Separator)
	r := registry{projects: []koewire.Project{{ID: "old"}, {ID: "new", RootDirectory: &root}}, sessions: []koewire.Session{
		{ProjectID: new("old"), FullPath: legacy}, {ProjectID: new("new"), FullPath: other},
	}}
	for _, path := range []string{disk, parent, e.home, refused, filepath.Join(refused, "nested"), inner} {
		r.projects = append(r.projects, koewire.Project{RootDirectory: &path})
	}
	if err := e.store.MigrateProjects(e.home, r); err != nil {
		t.Fatal(err)
	}
	reopened, err := foldertrust.Open(e.state)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.MigrateProjects(e.home, registry{projects: []koewire.Project{{RootDirectory: &other}}}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]koewire.FolderTrustDecision{
		root: "trusted", legacy: "trusted", inner: "declined", refused: "declined", filepath.Join(refused, "nested"): "declined", disk: "undecided", parent: "undecided", e.home: "undecided", other: "undecided",
	} {
		if got := reopened.Decision(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}

// One project of the old app, after the migration of an engine that had
// none: its folders only, and not the end of a migration still to run.
func TestTrustImported(t *testing.T) {
	e := newEnv(t)
	root, legacy, refused, other := e.folder(t, "project"), e.folder(t, "legacy"), e.folder(t, "declined"), e.folder(t, "other")
	e.trust(t, refused, false)
	for _, p := range []koewire.Project{{ID: "a", RootDirectory: &root}, {ID: "b"}, {ID: "c", RootDirectory: &refused}, {ID: "d", RootDirectory: &e.home}} {
		sessions := []koewire.Session{{ProjectID: new("b"), FullPath: legacy}, {ProjectID: new("a"), FullPath: other}, {FullPath: other}}
		if err := e.store.TrustImported(e.home, p, sessions); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]koewire.FolderTrustDecision{
		root: "trusted", legacy: "trusted", refused: "declined", e.home: "undecided", other: "undecided",
	} {
		if got := e.store.Decision(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
	if err := e.store.TrustImported("", koewire.Project{RootDirectory: &other}, nil); err == nil || e.store.Decision(other) != "undecided" {
		t.Error("trusted without knowing the home folder")
	}
	if err := e.store.MigrateProjects(e.home, registry{projects: []koewire.Project{{RootDirectory: &other}}}); err != nil || e.store.Decision(other) != "trusted" {
		t.Errorf("the import ended the migration: %v", err)
	}
}

func TestMigrationRetry(t *testing.T) {
	e := newEnv(t)
	root := e.folder(t, "project")
	r := registry{projects: []koewire.Project{{RootDirectory: &root}}}
	path := filepath.Join(e.state, foldertrust.File)
	mustMkdir(t, path)
	if err := e.store.MigrateProjects(e.home, r); err == nil || e.store.Decision(root) != "undecided" {
		t.Fatal("failed commit applied")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := e.store.MigrateProjects(e.home, r); err != nil || e.store.Decision(root) != "trusted" {
		t.Fatalf("retry: %v", err)
	}
}

func TestEmptyRegistryEndsMigration(t *testing.T) {
	e := newEnv(t)
	if err := e.store.MigrateProjects(e.home, registry{}); err != nil {
		t.Fatal(err)
	}
	reopened, err := foldertrust.Open(e.state)
	if err != nil {
		t.Fatal(err)
	}
	later := e.folder(t, "later")
	if err := reopened.MigrateProjects(e.home, registry{projects: []koewire.Project{{RootDirectory: &later}}}); err != nil {
		t.Fatal(err)
	}
	if reopened.Decision(later) != "undecided" {
		t.Fatal("migrated a later project")
	}
}

func TestMigrationSkipsHomeAliases(t *testing.T) {
	e := newEnv(t)
	alias := filepath.Join(filepath.Dir(e.home), "alias")
	if err := os.Symlink(e.home, alias); err != nil {
		t.Skip(err)
	}
	roots := []koewire.Project{{RootDirectory: &alias}}
	upper := filepath.Join(filepath.Dir(e.home), "HOME")
	if _, err := os.Stat(upper); err == nil {
		roots = append(roots, koewire.Project{RootDirectory: &upper})
	}
	if err := e.store.MigrateProjects(e.home, registry{projects: roots}); err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		if e.store.Decision(*root.RootDirectory) != "undecided" {
			t.Fatal("trusted a home alias")
		}
	}
}
