// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// projectsDirName is the store's folder under the package's: one file per
// project, <data>/mcpconfig/projects/<project id>.json.
const projectsDirName = "projects"

// StoreDir is the folder of the projects' own servers under dir, the
// package's folder (Deps.Dir).
func StoreDir(dir string) string { return filepath.Join(dir, projectsDirName) }

// Own is what a project keeps of its own: its servers (origin engine),
// which only its sessions get, and the names it turned off, whatever their
// scope.
type Own struct {
	// Servers are the project's own servers by name, as Claude Code
	// stores a definition.
	Servers map[string]koewire.McpServerDefinition
	// Disabled are the names of the servers turned off for the project:
	// its own, Claude Code's local or .mcp.json ones, or the user's.
	Disabled []string
	userOff  []string
}

// isDisabled reports whether the project turned name off.
func (o Own) isDisabled(name string) bool { return slices.Contains(o.Disabled, name) }

// Store keeps each project's own MCP servers and its switch, by project
// id, in <Dir>/<id>.json: private files (0600, platform.Secure where there
// is no mode) of the engine's data, never in a folder of the project nor in
// ~/.claude.json, so two projects that share a folder keep theirs apart.
// The file is
//
//	{"servers": {"<name>": <definition as ~/.claude.json has it>},
//	 "disabled": ["<name>", …]}
//
// Its definitions hold the project's credentials: nothing of them is
// logged. A Store with no Dir has nothing and writes nothing.
type Store struct {
	Dir string
}

// path is the file of project id; an id that is not a UUID has none, so
// no name can leave Dir.
func (s Store) path(id string) (string, error) {
	id = ids.Norm(id)
	if !ids.IsUUID(id) {
		return "", fmt.Errorf("mcpconfig: %q is not a project id", id)
	}
	return filepath.Join(s.Dir, id+".json"), nil
}

// Load is project id's own servers and switch: empty when it has none (no
// file, no Dir or no project). A file that cannot be read or is not the
// store's JSON is an error, and is not written over.
func (s Store) Load(id string) (Own, error) {
	if s.Dir == "" || id == "" {
		return Own{}, nil
	}
	path, err := s.path(id)
	if err != nil {
		return Own{}, err
	}
	return loadFile(path)
}
func loadFile(path string) (Own, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Own{}, nil
	}
	if err != nil {
		return Own{}, fmt.Errorf("read the project's MCP servers: %w", err)
	}
	v, err := decodeJSON(data)
	obj, ok := v.(map[string]any)
	if err != nil || !ok {
		return Own{}, fmt.Errorf("the project's MCP servers file %s is not a JSON object", filepath.Base(path))
	}
	own := Own{Disabled: stringList(obj["disabled"])}
	if list := servers(obj["servers"]); len(list) > 0 {
		own.Servers = list
	}
	return own, nil
}

// Save writes own as project id's file (0600, atomically), or removes it
// when own is empty.
func (s Store) Save(id string, own Own) error {
	if s.Dir == "" {
		return errors.New("mcpconfig: no store")
	}
	path, err := s.path(id)
	if err != nil {
		return err
	}
	return s.saveFile(path, own)
}
func (s Store) saveFile(path string, own Own) error {
	if len(own.Servers) == 0 && len(own.Disabled) == 0 {
		return removeFile(path)
	}
	doc := struct {
		Servers  map[string]json.RawMessage `json:"servers"`
		Disabled []string                   `json:"disabled"`
	}{Servers: map[string]json.RawMessage{}, Disabled: nonNil(own.Disabled)}
	for name, def := range own.Servers {
		raw, err := DefinitionJSON(def)
		if err != nil {
			return err
		}
		doc.Servers[name] = raw
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := platform.EnsureDir(s.Dir); err != nil {
		return err
	}
	return platform.WriteFileAtomic(path, b.Bytes())
}

// Delete removes project id's file, if it has one: the project is gone.
func (s Store) Delete(id string) error {
	if s.Dir == "" {
		return nil
	}
	path, err := s.path(id)
	if err != nil {
		return err
	}
	return removeFile(path)
}

// Sweep removes the files of the projects exists says are gone, and
// returns the ids it removed: what a deleted project kept (Delete) while
// nobody heard of the deletion.
func (s Store) Sweep(exists func(id string) bool) []string {
	var gone []string
	for _, id := range s.Projects() {
		if !exists(id) && s.Delete(id) == nil {
			gone = append(gone, id)
		}
	}
	return gone
}

// RemoveTemp removes the temporary files a write cut off left in Dir
// (platform.WriteFileAtomic's .<id>.json.tmp-*), and returns their names.
// Call it with no write in flight.
func (s Store) RemoveTemp() []string {
	if s.Dir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if name := e.Name(); strings.HasPrefix(name, ".") && strings.Contains(name, ".json.tmp-") && e.Type().IsRegular() &&
			removeFile(filepath.Join(s.Dir, name)) == nil {
			out = append(out, name)
		}
	}
	return out
}

// Projects are the ids of the projects that have a file.
func (s Store) Projects() []string {
	if s.Dir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && e.Type().IsRegular() && ids.IsUUID(id) {
			out = append(out, id)
		}
	}
	return out
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// The user switch has a separate file outside the UUID namespace, so
// sweeping removed projects never sweeps it.
func (s Store) userDisabled() ([]string, error) {
	if s.Dir == "" {
		return nil, nil
	}
	o, err := loadFile(filepath.Join(s.Dir, "user.json"))
	return o.Disabled, err
}
func (s Store) saveDisabled(off []string) error {
	if s.Dir == "" {
		return errors.New("no MCP store")
	}
	return s.saveFile(filepath.Join(s.Dir, "user.json"), Own{Disabled: off})
}
