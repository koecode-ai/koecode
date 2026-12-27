// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package folderkey is how the engine names a folder in the files it and
// the agents keep per folder (the MCP configuration, the user's trust in
// folders, Claude Code's projects): its path with the symlinks resolved,
// also before it exists, and the root of the git repository that holds
// it. The domain areas that share it import it (they do not import each
// other).
package folderkey

import (
	"os"
	"path/filepath"

	"golang.org/x/text/unicode/norm"
)

// Resolved is folder absolute and clean with its symlinks resolved. A
// folder that does not exist yet (a new project's, created after its trust
// was decided) is its nearest existing folder, symlinks resolved, with the
// rest of the path: the path it will resolve to once created, also under a
// linked folder (macOS's /tmp, Fedora Atomic's /home). Only absolute and
// clean when no folder of it can be resolved.
func Resolved(folder string) string {
	abs, err := filepath.Abs(folder)
	if err != nil {
		abs = filepath.Clean(folder)
	}
	rest := ""
	for dir := abs; ; {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return abs
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}

// Canonical is Resolved in NFC: the form in which a folder is compared
// with the one an agent reports (a hook's cwd), and the one agents key a
// folder by (Claude Code's projects).
func Canonical(folder string) string {
	return NFC(Resolved(folder))
}

// NFC is path in NFC, as Canonical spells one; its symlinks stay as they
// are.
func NFC(path string) string { return norm.NFC.String(path) }

// ClaudeProject is folder's entry in projects of Claude Code's
// ~/.claude.json, the key both its folder trust and its local MCP servers
// go by: the root of its git repository (RepoRoot) with forward slashes.
// On Windows the CLI spells a folder so (measured on CLI 2.1.346:
// `C:/work/web`), and an entry with backslashes, or with the drive
// letter in another case, is another folder to it. Elsewhere it is
// RepoRoot.
func ClaudeProject(folder string) string {
	return filepath.ToSlash(RepoRoot(folder))
}

// RepoRoot is the root of the git repository that contains folder, or the
// folder, symlinks resolved (Resolved): the folder of the entry of
// projects in ~/.claude.json that Claude Code uses for folder (checked on
// CLI 2.1.311: a folder inside a repository shares its root's entry),
// which ClaudeProject spells as the CLI does.
func RepoRoot(folder string) string {
	resolved := Resolved(folder)
	for dir := resolved; ; {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return resolved
		}
		dir = parent
	}
}
