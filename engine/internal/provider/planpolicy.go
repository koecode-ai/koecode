// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

// PlanPolicy is the fixed permission rule of a plan agent that is not
// `claude -p`: nobody can answer it
// during its run, so every permission it asks is answered at once. It may
// write in its worktree (Dir) and the paths its Edit rules name (Writes),
// read in its read folders (ReadDirs and its Read rules) and run the
// KoeCode tools of its role (Tools, as mcp__koecode__<tool>); everything
// else is refused.
type PlanPolicy struct {
	// Dir is the agent's worktree: it reads, writes and runs commands there.
	Dir string
	// ReadDirs are the folders it may only read.
	ReadDirs []string
	// Writes are the files and folders outside Dir it may write (explicit Edit rules).
	Writes []string
	// Tools are the tools it runs without asking (PrintJob.AllowedTools):
	// its role's KoeCode tools among them.
	Tools []string
}

// PlanPolicyFor is the policy of job. Its folders come from AddDirs and
// from the path rules of AllowedTools, in Claude Code's form, which the
// plans write for every agent: «Edit(//<path>)» for a file it may write,
// «Edit(//<folder>/**)» and «Read(//<folder>/**)» for a folder.
func PlanPolicyFor(job PrintJob) PlanPolicy {
	p := PlanPolicy{Dir: job.Dir, ReadDirs: slices.Clone(job.AddDirs), Tools: job.AllowedTools}
	for _, rule := range job.AllowedTools {
		if path, ok := ruleAbsPath(rule, "Edit"); ok {
			p.Writes = append(p.Writes, path)
		} else if path, ok := ruleAbsPath(rule, "Read"); ok {
			p.ReadDirs = append(p.ReadDirs, path)
		}
	}
	return p
}

// FolderRule gives Claude Code access to a folder and its contents for
// tool (Read, Edit). On Windows C:\Work\ana becomes /c/Work/ana.
func FolderRule(tool, folder string) string {
	return tool + "(/" + rulePath(folder) + "/**)"
}

// rulePath is the absolute path in a rule's form: with forward slashes,
// and a drive (C:) as the folder /c, as Claude Code writes Windows paths
// before it matches them. Elsewhere it is the path itself.
func rulePath(path string) string {
	if vol := filepath.VolumeName(path); len(vol) == 2 && vol[1] == ':' {
		return "/" + strings.ToLower(vol[:1]) + filepath.ToSlash(path[2:])
	}
	return filepath.ToSlash(path)
}

// ruleAbsPath is the absolute path of a Claude Code path rule «Tool(//<path>)»
// for tool, without a trailing «/**»: the path of a file or folder.
func ruleAbsPath(rule, tool string) (string, bool) {
	arg, ok := strings.CutPrefix(rule, tool+"(/")
	if !ok || !strings.HasSuffix(arg, ")") {
		return "", false
	}
	path := strings.TrimSuffix(strings.TrimSuffix(arg, ")"), "/**")
	if filepath.Separator == '\\' && len(path) >= 2 && path[0] == '/' && isDriveLetter(path[1]) && (len(path) == 2 || path[2] == '/') {
		path = strings.ToUpper(path[1:2]) + ":" + path[2:]
		if len(path) == 2 {
			path += "/"
		}
	}
	if !filepath.IsAbs(path) {
		return "", false
	}
	return filepath.Clean(path), true
}

// isDriveLetter reports whether c is an ASCII letter, a Windows drive's.
func isDriveLetter(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// pathKeys are the input fields that name a path, in the tools of every
// built-in agent (Claude Code's file_path, OpenCode's filePath, ACP's
// locations, Codex's cwd…).
var pathKeys = []string{"file_path", "filePath", "filepath", "path", "notebook_path", "cwd", "workdir", "directory", "dir"}

// writeWords name a tool that changes files.
var writeWords = []string{"write", "edit", "patch", "delete", "remove", "move", "rename", "create", "apply"}

// Allow reports whether the agent may run tool with input: AllowCall,
// with the paths input names and, by its name, whether tool changes files.
func (p PlanPolicy) Allow(tool string, input json.RawMessage) bool {
	return p.AllowCall(tool, isWriteTool(tool), inputPaths(input))
}

// AllowCall is the plan agent's rule, the one every agent's answers
// follow: a KoeCode tool is allowed only when it is one of Tools; another
// MCP server's tool never. A call that names paths is allowed when every
// path is inside Dir or Writes, or, for one that does not change files
// (write false), inside Dir, Writes or a read folder. A call that names
// no path (a shell command in the agent's folder, a search) is allowed:
// it runs in the worktree.
func (p PlanPolicy) AllowCall(tool string, write bool, paths []string) bool {
	if name, ok := strings.CutPrefix(tool, "mcp__"); ok {
		if _, rest, found := strings.Cut(name, "__"); found && rest != "" {
			return slices.Contains(p.Tools, tool)
		}
		return false
	}
	for _, path := range paths {
		if !p.AllowPath(path, write) {
			return false
		}
	}
	return true
}

// AllowPath reports whether path (absolute, or relative to Dir, as
// AgentPath reads it) is in the agent's worktree or one of its Writes, or
// in a read folder when it is not written, by its real path (PathInside: a
// link that leaves them is outside).
func (p PlanPolicy) AllowPath(path string, write bool) bool {
	path = AgentPath(p.Dir, path)
	if path == "" {
		return false
	}
	if PathInside(p.Dir, path) {
		return true
	}
	for _, w := range p.Writes {
		if PathInside(w, path) {
			return true
		}
	}
	if write {
		return false
	}
	for _, d := range p.ReadDirs {
		if PathInside(d, path) {
			return true
		}
	}
	return false
}

// isWriteTool reports whether tool, by its name, changes files.
func isWriteTool(tool string) bool {
	t := strings.ToLower(tool)
	for _, w := range writeWords {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// inputPaths are the paths input names, at its top level or in a list of
// locations ({"locations":[{"path":…}]}, ACP's).
func inputPaths(input json.RawMessage) []string {
	obj := JSONObject(input)
	if obj == nil {
		return nil
	}
	var out []string
	add := func(m map[string]any) {
		for _, k := range pathKeys {
			if s, ok := m[k].(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	add(obj)
	for _, k := range []string{"locations", "paths", "files"} {
		list, _ := obj[k].([]any)
		for _, v := range list {
			switch v := v.(type) {
			case string:
				out = append(out, v)
			case map[string]any:
				add(v)
			}
		}
	}
	return out
}
