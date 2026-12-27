// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/wire/koewire"
)

// Files are the places Claude Code keeps its configuration for a user
// whose home folder is Home; tests use a temporary one.
type Files struct {
	Home string
}

// ClaudeConfig is ~/.claude.json.
func (f Files) ClaudeConfig() string { return filepath.Join(f.Home, ".claude.json") }

// UserSettings is ~/.claude/settings.json.
func (f Files) UserSettings() string { return filepath.Join(f.Home, ".claude", "settings.json") }

// LocalSettings is the settings.local.json of folder, the file the editor
// writes approvals and deny rules to.
func LocalSettings(folder string) string {
	return filepath.Join(folder, ".claude", "settings.local.json")
}

// ProjectServer is a server of a .mcp.json and the file that defines it.
type ProjectServer struct {
	Definition koewire.McpServerDefinition
	File       string
}

// FolderConfig is one folder's view of the configuration.
type FolderConfig struct {
	// Folder is the folder as given.
	Folder string
	// Key is its entry in projects of ~/.claude.json, as Claude Code
	// spells it (folderkey.ClaudeProject): the root of the git repository
	// that contains it, or the folder, symlinks resolved.
	Key string
	// Local are the servers of the entry (local scope).
	Local map[string]koewire.McpServerDefinition
	// Disabled is disabledMcpServers of the entry.
	Disabled []string
	// Project are the servers of every .mcp.json from the folder up to /,
	// the closest file winning.
	Project map[string]ProjectServer
	// Approved, Rejected and ApproveAll are the approvals of project
	// servers (enabledMcpjsonServers, disabledMcpjsonServers,
	// enableAllProjectMcpServers) from every source.
	Approved, Rejected map[string]bool
	ApproveAll         bool
	// LocalDeny is permissions.deny of the folder's settings.local.json,
	// the file the editor writes; OtherDeny the rules of the other
	// settings files, which it only reads.
	LocalDeny, OtherDeny map[string]bool
}

// Approval is the approval of the project server name in the folder.
func (c *FolderConfig) Approval(name string) koewire.McpApproval {
	switch {
	case c.Rejected[name]:
		return koewire.McpApprovalRejected
	case c.ApproveAll || c.Approved[name]:
		return koewire.McpApprovalApproved
	}
	return koewire.McpApprovalPending
}

// Denied reports whether rule is in a permissions.deny the folder reads.
func (c *FolderConfig) Denied(rule string) bool {
	return c.LocalDeny[rule] || c.OtherDeny[rule]
}

func (c *FolderConfig) isDisabled(name string) bool {
	for _, n := range c.Disabled {
		if n == name {
			return true
		}
	}
	return false
}

// Snapshot is the configuration of a set of folders.
type Snapshot struct {
	User    map[string]koewire.McpServerDefinition
	Folders []FolderConfig
	// Own is what the project of those folders keeps of its own (Store),
	// empty when the snapshot is of no project.
	Own Own
	// ConfigErr is why ~/.claude.json could not be read; the snapshot then
	// reads it as empty (nil when it was read, or does not exist).
	ConfigErr error
}

// errUnreadable is ~/.claude.json present but not a JSON object.
var errUnreadable = errors.New("~/.claude.json is not a JSON object")

// readClaudeConfig reads ~/.claude.json: empty when it does not exist, an
// error when it cannot be read or is not a JSON object.
func (f Files) readClaudeConfig() (map[string]any, error) {
	data, err := os.ReadFile(f.ClaudeConfig())
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read ~/.claude.json: %w", err)
	}
	v, err := decodeJSON(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errUnreadable, err)
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errUnreadable
	}
	return obj, nil
}

// UserServers are the servers of the user scope; an absent or unreadable
// ~/.claude.json has none (the error says why it could not be read).
func (f Files) UserServers() (map[string]koewire.McpServerDefinition, error) {
	config, err := f.readClaudeConfig()
	if err != nil {
		return map[string]koewire.McpServerDefinition{}, err
	}
	return servers(config["mcpServers"]), nil
}

// Snapshot reads the configuration of folders. An absent or unreadable
// ~/.claude.json reads as empty (ConfigErr); the other files that cannot
// be read count as empty too.
func (f Files) Snapshot(folders []string) Snapshot {
	config, err := f.readClaudeConfig()
	if err != nil {
		config = map[string]any{}
	}
	projects, _ := config["projects"].(map[string]any)
	userSettings := readJSONObject(f.UserSettings())
	snap := Snapshot{User: servers(config["mcpServers"]), ConfigErr: err}
	for _, folder := range folders {
		snap.Folders = append(snap.Folders, folderConfig(folder, projects, userSettings))
	}
	return snap
}

func folderConfig(folder string, projects map[string]any, userSettings map[string]any) FolderConfig {
	resolved := folderkey.Resolved(folder)
	root := folderkey.RepoRoot(folder)
	key := folderkey.ClaudeProject(folder)
	entry, _ := projects[key].(map[string]any)
	c := FolderConfig{
		Folder:    folder,
		Key:       key,
		Local:     servers(entry["mcpServers"]),
		Disabled:  stringList(entry["disabledMcpServers"]),
		Project:   projectServers(resolved),
		Approved:  map[string]bool{},
		Rejected:  map[string]bool{},
		LocalDeny: map[string]bool{},
		OtherDeny: map[string]bool{},
	}
	localSettings := readJSONObject(LocalSettings(folder))
	others := []map[string]any{userSettings}
	settingsFolders := []string{resolved}
	if root != resolved {
		settingsFolders = append(settingsFolders, root)
	}
	for _, sf := range settingsFolders {
		others = append(others, readJSONObject(filepath.Join(sf, ".claude", "settings.json")))
		if sf != resolved {
			others = append(others, readJSONObject(LocalSettings(sf)))
		}
	}
	// CLI 2.1.311 moves the approvals from ~/.claude.json into
	// settings.local.json; older entries may still hold them.
	for _, src := range append([]map[string]any{entry, localSettings}, others...) {
		for _, n := range stringList(src["enabledMcpjsonServers"]) {
			c.Approved[n] = true
		}
		for _, n := range stringList(src["disabledMcpjsonServers"]) {
			c.Rejected[n] = true
		}
		if b, _ := src["enableAllProjectMcpServers"].(bool); b {
			c.ApproveAll = true
		}
	}
	for _, r := range denyRules(localSettings) {
		c.LocalDeny[r] = true
	}
	for _, src := range others {
		for _, r := range denyRules(src) {
			c.OtherDeny[r] = true
		}
	}
	return c
}

func denyRules(settings map[string]any) []string {
	perms, _ := settings["permissions"].(map[string]any)
	return stringList(perms["deny"])
}

// projectServers merges the .mcp.json files from folder up to /, the
// closest file winning.
func projectServers(folder string) map[string]ProjectServer {
	result := map[string]ProjectServer{}
	for dir := folder; ; {
		file := filepath.Join(dir, ".mcp.json")
		for name, d := range servers(readJSONObject(file)["mcpServers"]) {
			if _, ok := result[name]; !ok {
				result[name] = ProjectServer{Definition: d, File: file}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return result
		}
		dir = parent
	}
}

// readJSONObject reads a JSON object file; anything else (absent,
// unreadable, not an object) is empty.
func readJSONObject(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	v, err := decodeJSON(data)
	if err != nil {
		return map[string]any{}
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return obj
}

func servers(v any) map[string]koewire.McpServerDefinition {
	obj, _ := v.(map[string]any)
	result := make(map[string]koewire.McpServerDefinition, len(obj))
	for name, raw := range obj {
		if def, ok := raw.(map[string]any); ok {
			result[name] = ParseDefinition(def)
		}
	}
	return result
}

func stringList(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
