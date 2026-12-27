// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package foldertrust is the user's trust in the folders of their projects,
// decided once per folder and kept by the engine, and its grant to each
// agent as the agent declares it (provider.FolderTrust): a key of its
// config file, written with the mcpconfig Writer, or options it is
// launched with. Nothing is granted without the user's decision, except for
// existing projects at upgrade and Koe's folder outside a git repository, which the engine trusts itself,
// and no key is ever typed into an agent's terminal.
package foldertrust

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// File is the decisions, in the engine's state folder.
const File = "folder-trust.json"

// By is who decided a folder's trust.
type By string

const (
	// ByUser: the user, from an app (folder_trust.set).
	ByUser By = "user"
	// ByEngine: the engine, for Koe's folder outside a git repository.
	ByEngine          By = "engine"
	ByExistingProject By = "existing_project"
)

// decision is one folder's.
type decision struct {
	Trusted bool      `json:"trusted"`
	By      By        `json:"by"`
	At      time.Time `json:"at"`
}

// data is File: the decisions by folder, symlinks resolved.
type data struct {
	ProjectsMigrated bool                `json:"projects_migrated,omitempty"`
	Folders          map[string]decision `json:"folders,omitempty"`
}

// Store is the decisions, the source of truth of the user's trust: an
// agent's own record of it is only written from here.
type Store struct {
	f   *jsonfile.File[data]
	now func() time.Time
}

// Open opens File in dir; a missing file has no decision.
func Open(dir string) (*Store, error) {
	f, _, err := jsonfile.Open(filepath.Join(dir, File), jsonfile.Options[data]{})
	if err != nil {
		return nil, err
	}
	return &Store{f: f, now: time.Now}, nil
}

// Decision is the user's decision on folder: the one made on it or on the
// nearest folder that holds it, as an agent's trust covers the folders
// below; undecided when there is none.
func (s *Store) Decision(folder string) koewire.FolderTrustDecision {
	key := folderkey.Resolved(folder)
	var out koewire.FolderTrustDecision
	s.f.View(func(d *data) { out = d.decision(key) })
	return out
}

func (d *data) decision(dir string) koewire.FolderTrustDecision {
	for {
		if dec, ok := d.Folders[dir]; ok {
			if dec.Trusted {
				return koewire.FolderTrustDecisionTrusted
			}
			return koewire.FolderTrustDecisionDeclined
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return koewire.FolderTrustDecisionUndecided
		}
		dir = parent
	}
}

// MigrateProjects runs before the engine accepts any new projects. Even
// an empty registry must commit the marker with the decisions.
func (s *Store) MigrateProjects(home string, registry interface {
	Projects() []koewire.Project
	Sessions() []koewire.Session
}) error {
	return s.f.Update(func(d *data) error {
		if d.ProjectsMigrated {
			return jsonfile.ErrUnchanged
		}
		if err := d.trustExisting(home, registry.Projects(), registry.Sessions(), s.now().UTC()); err != nil {
			return err
		}
		d.ProjectsMigrated = true
		return nil
	})
}

// TrustImported does for one project of the old app, which reaches the
// engine after MigrateProjects, what that did for those it had. The project
// and its sessions are the old app's own data, never a client's.
func (s *Store) TrustImported(home string, project koewire.Project, sessions []koewire.Session) error {
	return s.f.Update(func(d *data) error {
		return d.trustExisting(home, []koewire.Project{project}, sessions, s.now().UTC())
	})
}

// trustExisting trusts the folders of projects the user already had: each
// one's root or, without one, its sessions' folders. It keeps every earlier
// decision and leaves out home, the folders that hold it and disk roots.
func (d *data) trustExisting(home string, projects []koewire.Project, sessions []koewire.Session, at time.Time) error {
	if !filepath.IsAbs(home) {
		return ErrFolder
	}
	protected := map[string]os.FileInfo{}
	for dir := folderkey.Resolved(home); ; dir = filepath.Dir(dir) {
		protected[dir], _ = os.Stat(dir)
		if filepath.Dir(dir) == dir {
			break
		}
	}
	add := func(path string) {
		if !filepath.IsAbs(path) {
			return
		}
		key := folderkey.Resolved(path)
		if _, skip := protected[key]; skip || filepath.Dir(key) == key || d.decision(key) != koewire.FolderTrustDecisionUndecided {
			return
		}
		// Case and Unicode aliases on insensitive volumes can survive link resolution.
		if info, err := os.Stat(key); err == nil {
			for _, ancestor := range protected {
				if ancestor != nil && os.SameFile(info, ancestor) {
					return
				}
			}
		}
		d.set(key, true, ByExistingProject, at)
	}
	rootless := map[string]bool{}
	for _, p := range projects {
		if p.RootDirectory == nil || *p.RootDirectory == "" {
			rootless[p.ID] = true
			continue
		}
		add(*p.RootDirectory)
	}
	if len(rootless) > 0 {
		for _, session := range sessions {
			if session.ProjectID != nil && rootless[*session.ProjectID] {
				add(session.FullPath)
			}
		}
	}
	return nil
}

func (d *data) set(key string, trusted bool, by By, at time.Time) {
	if d.Folders == nil {
		d.Folders = map[string]decision{}
	}
	d.Folders[key] = decision{Trusted: trusted, By: by, At: at}
}

// Set keeps the decision on folder.
func (s *Store) Set(folder string, trusted bool, by By) error {
	if folder == "" || !filepath.IsAbs(folder) {
		return ErrFolder
	}
	key := folderkey.Resolved(folder)
	return s.f.Update(func(d *data) error {
		d.set(key, trusted, by, s.now().UTC())
		return nil
	})
}

// ErrFolder: a folder that is not an absolute path.
var ErrFolder = errors.New("foldertrust: the folder must be an absolute path")

// ConfigWriter writes an agent's JSON file: a value at a key, or an entry
// of a list, unless the file already holds it, keeping a copy of the file
// before its first write. The assembly hands the engine's one writer of
// the agents' files (mcpconfig.Writer), which the MCP configuration uses
// too.
type ConfigWriter interface {
	SetValue(file string, path []string, value any) error
	AddToList(file string, path []string, item string, lineComments bool) error
}

// Granter grants a session's agent the user's trust in its folder.
type Granter struct {
	Store *Store
	// Writer writes an agent's config files, with their backups.
	Writer ConfigWriter
	// Home is the user's home folder; "" reads it at each grant
	// (os.UserHomeDir), as the engine finds Koe's folder and the agents'
	// MCP servers when it needs them.
	Home string
	// Getenv reads the engine's environment (os.Getenv when nil): the
	// variables that move an agent's files.
	Getenv func(string) string
	// Log may be nil.
	Log *slog.Logger
}

// Grant applies agent's grant (provider.FolderTrust) for folder when the
// user trusts it, before the session's agent starts: it writes the key of
// a config grant and returns the launch options of an args grant. Koe's
// folder (koe) outside a git repository is trusted by the engine the first
// time, as Koe works there by design. The home folder is never granted: a
// trust there would cover every folder of the user's. The folder goes by
// its key as the agent spells it (provider.FolderTrust GitRoot, Slashes). A write that fails
// is logged and leaves the agent to ask the user itself.
func (g *Granter) Grant(agent provider.AgentInfo, folder string, koe bool) ([]string, error) {
	t := agent.FolderTrust
	if folder == "" || g.Store == nil {
		return nil, provider.ErrFolderUntrusted
	}
	if koe && g.Store.Decision(folder) == koewire.FolderTrustDecisionUndecided && !inGitRepo(folder) {
		if err := g.Store.Set(folder, true, ByEngine); err != nil {
			g.warn("Koe's folder not trusted", agent, err)
		}
	}
	if g.Store.Decision(folder) != koewire.FolderTrustDecisionTrusted {
		return nil, provider.ErrFolderUntrusted
	}
	key := folderkey.Resolved(folder)
	if t.GitRoot {
		key = folderkey.RepoRoot(folder)
	}
	home := g.home()
	if home != "" && key == folderkey.Resolved(home) {
		return nil, errors.New("folder trust grant unavailable")
	}
	if t.Slashes {
		key = filepath.ToSlash(key)
	}
	switch t.Kind {
	case provider.FolderTrustSession:
		if t.TerminalOnly {
			return nil, nil
		}
	case provider.FolderTrustArgs:
		return append([]string(nil), t.Args...), nil
	case provider.FolderTrustConfig:
		if err := g.write(t, key, home); err != nil {
			g.warn("folder trust not written", agent, err)
			return nil, err
		}
		return nil, nil
	}
	return nil, errors.New("folder trust grant unavailable")
}

// home is the user's home folder: Home, else the engine's at this moment.
func (g *Granter) home() string {
	if g.Home != "" {
		return g.Home
	}
	home, _ := os.UserHomeDir()
	return home
}

// write writes t's config grant of the folder key, its file under home.
func (g *Granter) write(t provider.FolderTrust, key, home string) error {
	if g.Writer == nil {
		return errors.New("no writer")
	}
	file := g.file(t.File, home)
	if file == "" {
		return errors.New("no file")
	}
	path := make([]string, len(t.Path))
	for i, p := range t.Path {
		if p == provider.FolderTrustFolder {
			p = key
		}
		path[i] = p
	}
	if t.List {
		return g.Writer.AddToList(file, path, key, t.File.LineComments)
	}
	return g.Writer.SetValue(file, path, t.Value)
}

// file is the path of f: in the folder its variable names, or under the
// home folder home; "" without either.
func (g *Granter) file(f provider.FolderTrustFile, home string) string {
	if filepath.IsAbs(f.Dir) {
		return filepath.Join(f.Dir, f.Name)
	}
	getenv := g.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if f.DirEnv != "" {
		if dir := getenv(f.DirEnv); dir != "" {
			return filepath.Join(dir, f.Name)
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, filepath.FromSlash(f.Dir), f.Name)
}

func (g *Granter) warn(msg string, agent provider.AgentInfo, err error) {
	if g.Log != nil {
		g.Log.Warn(msg, "agent", agent.ID, "err", err)
	}
}

// inGitRepo reports whether folder is inside a git repository: its key in
// Claude Code's sense is not the folder itself, or the folder holds .git.
func inGitRepo(folder string) bool {
	if folderkey.RepoRoot(folder) != folderkey.Resolved(folder) {
		return true
	}
	_, err := os.Lstat(filepath.Join(folderkey.Resolved(folder), ".git"))
	return err == nil
}
