// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// DirName is the package's folder in the engine's data folder; the copies
// of ~/.claude.json and of the other agents' files the Writer writes go to
// its backups folder (BackupDir).
const DirName = "mcpconfig"

// keptBackups is how many copies of each file are kept.
const keptBackups = 10

// backupPrefix starts the name of every copy of ~/.claude.json; the rest is
// a UTC time stamp, so the names sort by time.
const backupPrefix = "claude.json."

// maxBackupPrefix is the longest prefix of a copy's name that names its
// file by its path (backupPrefixOf), within a file name's 255 bytes with
// the time stamp.
const maxBackupPrefix = 200

// backupPrefixOf starts the name of every copy of file, the rest a UTC time
// stamp: backupPrefix for ~/.claude.json, and for any other file its whole
// path, escaped («%2Fhome%2Fana%2F.copilot%2Fconfig.json@»), so two files
// of the same name (another agent's settings.json, a .claude.json under
// CLAUDE_CONFIG_DIR) never share their copies, and each copy says which
// file it is. No escaped path holds «@», so no file's prefix starts
// another's; a path too long for a file name goes by its SHA-256 instead.
func (w *Writer) backupPrefixOf(file string) string {
	if file == w.Files.ClaudeConfig() {
		return backupPrefix
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		abs = filepath.Clean(file)
	}
	prefix := url.QueryEscape(abs) + "@"
	if len(prefix) > maxBackupPrefix {
		sum := sha256.Sum256([]byte(abs))
		prefix = "sha256-" + hex.EncodeToString(sum[:]) + "@"
	}
	return prefix
}

// BackupDir is where the copies of ~/.claude.json go, given the package's
// folder (<data>/mcpconfig): <data>/mcpconfig/backups.
func BackupDir(dir string) string { return filepath.Join(dir, "backups") }

// Writer writes the keys of Claude Code's files the CLI has no command for:
// disabledMcpServers of ~/.claude.json, and the approvals and deny rules of
// a folder's settings.local.json.
// Each write re-reads the file, patches only the text of the key it
// changes (SetJSONValue), writes atomically keeping the file's
// permissions, and re-reads it to check the change stuck; when it did not
// (a running CLI rewrote the file in between) it tries once more and then
// fails. Before its first write of ~/.claude.json, the Writer keeps a copy
// in BackupDir, which holds the last ten.
//
// One Writer lives as long as the engine: "first write" is per Writer. Its
// methods may be called from several goroutines; writes go one at a time.
// Values are never logged.
type Writer struct {
	Files Files
	// BackupDir is where the copies of ~/.claude.json go (BackupDir()).
	BackupDir string
	// Log may be nil.
	Log *slog.Logger

	mu sync.Mutex
	// backedUp are the files this Writer kept a copy of.
	backedUp map[string]bool
	// afterWrite runs after each write, before the check (tests use it to
	// rewrite the file as a running CLI would).
	afterWrite func(path string)
}

// change is one value to set in a JSON file.
type change struct {
	path  []string
	value any
}

// SetDisabled adds or removes name in disabledMcpServers of each entry of
// projects in ~/.claude.json, the list /mcp writes when a server is turned
// off in a folder; an entry given twice is written once (two folders of
// one git repository share it). A missing or unreadable ~/.claude.json is
// an error, and no file is created.
func (w *Writer) SetDisabled(name string, disabled bool, keys []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	seen := map[string]bool{}
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		path := []string{"projects", key, "disabledMcpServers"}
		err := w.update(w.Files.ClaudeConfig(), true, false, false, func(doc map[string]any) []change {
			list := stringList(valueAt(doc, path))
			if slices.Contains(list, name) == disabled {
				return nil
			}
			next := []string{}
			for _, n := range list {
				if n != name {
					next = append(next, n)
				}
			}
			if disabled {
				next = append(next, name)
			}
			return []change{{path, next}}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ApproveProjectServer approves the .mcp.json server name in each folder,
// as answering Claude Code's prompt does: in enabledMcpjsonServers of the
// folder's settings.local.json, and out of its disabledMcpjsonServers.
func (w *Writer) ApproveProjectServer(name string, folders []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, folder := range folders {
		err := w.update(LocalSettings(folder), false, false, false, func(doc map[string]any) []change {
			var changes []change
			enabled := stringList(doc["enabledMcpjsonServers"])
			if !slices.Contains(enabled, name) {
				changes = append(changes, change{[]string{"enabledMcpjsonServers"}, append(nonNil(enabled), name)})
			}
			if rejected := stringList(doc["disabledMcpjsonServers"]); slices.Contains(rejected, name) {
				changes = append(changes, change{[]string{"disabledMcpjsonServers"}, without(rejected, name)})
			}
			return changes
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// SetDenied adds (denied) or removes the permission rule (RuleTool) in
// permissions.deny of each folder's settings.local.json.
func (w *Writer) SetDenied(rule string, denied bool, folders []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, folder := range folders {
		err := w.update(LocalSettings(folder), false, false, false, func(doc map[string]any) []change {
			path := []string{"permissions", "deny"}
			deny := stringList(valueAt(doc, path))
			if slices.Contains(deny, rule) == denied {
				return nil
			}
			next := without(deny, rule)
			if denied {
				next = append(next, rule)
			}
			return []change{{path, next}}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// SetValue sets the value at path of the JSON file file, as SetJSONValue
// does, unless it already holds it: an agent's setting the engine writes
// for it (the user's trust in a folder, internal/domain/foldertrust). A
// missing file is created; file is backed up before the Writer's first
// write of it.
func (w *Writer) SetValue(file string, path []string, value any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.update(file, false, true, false, func(doc map[string]any) []change {
		if reflect.DeepEqual(valueAt(doc, path), normalized(value)) {
			return nil
		}
		return []change{{path, value}}
	})
}

// AddToList adds item to the list of strings at path of the JSON file file
// unless it is in it, as SetValue writes.
func (w *Writer) AddToList(file string, path []string, item string, lineComments bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.update(file, false, true, lineComments, func(doc map[string]any) []change {
		list := stringList(valueAt(doc, path))
		if slices.Contains(list, item) {
			return nil
		}
		return []change{{path, append(nonNil(list), item)}}
	})
}

// normalized is v as a decoded JSON document holds it.
func normalized(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	out, err := decodeJSON(data)
	if err != nil {
		return v
	}
	return out
}

// BackUp keeps a copy of ~/.claude.json in BackupDir unless this Writer
// already did; the CLI operations call it before a `claude mcp` command,
// which rewrites the file too. Without a ~/.claude.json there is nothing to
// keep.
func (w *Writer) BackUp() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.backUp(w.Files.ClaudeConfig(), "~/.claude.json")
}

// backUp keeps a copy of file, called label in errors, in BackupDir unless
// this Writer already did; without the file there is nothing to keep.
func (w *Writer) backUp(file, label string) error {
	if w.backedUp[file] {
		return nil
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "back up %s: %v", label, err)
	}
	if w.BackupDir == "" {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "back up %s: no backup folder", label)
	}
	// The copies are as secret as the file: the folder is private, and
	// on Windows, where a mode protects nothing, they inherit its DACL.
	if err := platform.EnsureDir(w.BackupDir); err != nil {
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "back up %s: %v", label, err)
	}
	prefix := w.backupPrefixOf(file)
	name := prefix + time.Now().UTC().Format("20060102T150405.000000000Z")
	if err := os.WriteFile(filepath.Join(w.BackupDir, name), data, 0o600); err != nil { //nolint:gosec // the backup folder is the engine's, the name a timestamp
		return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "back up %s: %v", label, err)
	}
	if w.backedUp == nil {
		w.backedUp = map[string]bool{}
	}
	w.backedUp[file] = true
	w.pruneBackups(prefix)
	return nil
}

// pruneBackups keeps the last keptBackups copies of one file: the names
// that start with its prefix (backupPrefixOf).
func (w *Writer) pruneBackups(prefix string) {
	entries, err := os.ReadDir(w.BackupDir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) && e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keptBackups {
		_ = os.Remove(filepath.Join(w.BackupDir, names[0]))
		names = names[1:]
	}
}

// update applies the changes that changes asks for on file: re-read, patch
// each value's text, write atomically, re-read and check that changes asks
// for nothing more; once more if it does, then an error. A file that must
// exist (~/.claude.json) and does not is an error; any other missing file
// starts empty. ~/.claude.json, and any file with backup, is backed up
// before its first write.
func (w *Writer) update(file string, mustExist, backup, lineComments bool, changes func(doc map[string]any) []change) error {
	isConfig := file == w.Files.ClaudeConfig()
	label := file
	if isConfig {
		label = "~/.claude.json"
	}
	backup = backup || isConfig
	for attempt := 0; attempt < 2; attempt++ {
		text, doc, err := readForPatch(file, mustExist, label, lineComments)
		if err != nil {
			return err
		}
		pending := changes(doc)
		if len(pending) == 0 {
			return nil
		}
		header, text := configHeader(lineComments, text)
		for _, c := range pending {
			if text, err = SetJSONValue(text, c.path, c.value); err != nil {
				return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "patch %s: %v", label, err)
			}
		}
		if _, err := decodeObject(text); err != nil {
			return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "patch %s: %v", label, err)
		}
		if backup {
			if err := w.backUp(file, label); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // the folder of an agent's config file in the user's home or project
			return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "write %s: %v", label, err)
		}
		if err := writeAtomically(file, append(header, text...)); err != nil {
			return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "write %s: %v", label, err)
		}
		if w.afterWrite != nil {
			w.afterWrite(file)
		}
		_, doc, err = readForPatch(file, mustExist, label, lineComments)
		if err != nil {
			return err
		}
		if len(changes(doc)) == 0 {
			return nil
		}
		if w.Log != nil {
			w.Log.Warn("mcp config file changed under the engine's write, retrying", "file", label, "attempt", attempt+1)
		}
	}
	return rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s was rewritten by another process twice; the change did not stick", label)
}

// readForPatch reads file and decodes it as an object. A missing file is
// empty unless it must exist.
func readForPatch(file string, mustExist bool, label string, lineComments bool) ([]byte, map[string]any, error) {
	text, err := os.ReadFile(file)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !mustExist:
		return nil, map[string]any{}, nil
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s does not exist", label)
	case err != nil:
		return nil, nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "read %s: %v", label, err)
	}
	if len(strings.TrimSpace(string(text))) == 0 && !mustExist {
		return text, map[string]any{}, nil
	}
	_, body := configHeader(lineComments, text)
	doc, err := decodeObject(body)
	if err != nil {
		return nil, nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s is not a JSON object", label)
	}
	return text, doc, nil
}

func decodeObject(text []byte) (map[string]any, error) {
	v, err := decodeJSON(text)
	if err != nil {
		return nil, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errInvalidJSON
	}
	return obj, nil
}

// writeAtomically replaces path with data so a reader never sees half a
// file (platform.WriteFileAtomicIn). The file keeps path's permissions (0600
// for a new one), and a symlink at path is followed, so the file it points
// to is the one replaced.
func writeAtomically(path string, data []byte) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	return platform.WriteFileAtomicIn(root, filepath.Base(path), data, platform.FileMode)
}

// valueAt is the value at path of nested objects, nil when it is missing.
func valueAt(doc map[string]any, path []string) any {
	var cur any = doc
	for _, key := range path {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[key]
	}
	return cur
}

func without(list []string, s string) []string {
	out := []string{}
	for _, e := range list {
		if e != s {
			out = append(out, e)
		}
	}
	return out
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// Copilot prefixes config.json with // lines. Keep them byte for byte outside
// the JSON patcher. Comments within the object are rejected.
func configHeader(lineComments bool, text []byte) ([]byte, []byte) {
	body := text
	if lineComments {
		for {
			line := bytes.TrimLeft(body, " \t\r\n")
			if !bytes.HasPrefix(line, []byte("//")) {
				break
			}
			_, rest, ok := bytes.Cut(line, []byte("\n"))
			if !ok {
				break
			}
			body = rest
		}
	}
	return text[:len(text)-len(body)], body
}
