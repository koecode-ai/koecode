// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package recordings holds ACP conversations recorded from the real ACP
// agents of the engine's catalogue (Gemini CLI, GitHub Copilot CLI, Grok
// Build) against the scripted model (fakeacp/scriptedmodel), with the
// engine's ACP provider as their client, and the format fakeacp replays
// them from. See README.md for what each one holds and how to record them
// again (`go test -tags acp_record`).
//
// A recording is a JSON-lines file named <agent>_<scenario> (Name). Its
// first line is the Meta; then every message the engine sent the agent
// (Kind "client") is followed by the messages the agent sent until the
// engine's next one (Kind "agent"): a recfile.RPCStep.
//
// Values that change from run to run or name the recording machine are
// placeholders (recfile.Normalizer with Rules): Session for the agent's
// session id, Dir for the session's folder, Home for the agent's home,
// Root for the recorder's temporary folder, MCPCommand for the command of
// the engine's MCP server, Install for the agent's installation, and
// recfile.UUID(n) for every other UUID,
// numbered in the order they first come. fakeacp gives each a new value.
package recordings

import (
	"embed"
	"io"
	"regexp"
	"strings"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Placeholders in a recording.
const (
	Session    = "{{session}}"
	Dir        = "{{dir}}"
	Home       = "{{home}}"
	Root       = "{{root}}"
	MCPCommand = "{{koecode_mcp}}"
	// Install is the folder the agent is installed in (an npm package's
	// node_modules, else its executable's folder).
	Install = "{{install}}"
)

// Line kinds.
const (
	KindMeta   = recfile.KindMeta
	KindClient = "client"
	KindAgent  = "agent"
)

// Ext is the extension of a recording file.
const Ext = ".jsonl"

// Rules are what a recording normalizes besides its folders, ids and
// timestamps: the numbers that are times or that count the run (and
// usage_update's used, which Copilot estimates a few tokens apart from
// run to run, with the time in its prompt), the environment a command is
// given (Grok's, made from a map, in any order) and the texts that name a
// machine (this one, or the agent's build machine).
var Rules = recfile.Rules{
	Volatile: func(key string) bool {
		return strings.HasSuffix(key, "Ms") || strings.HasSuffix(key, "_ms") || strings.HasSuffix(key, "At") || key == "pid" || key == "used"
	},
	Sorted: []string{"env"},
	Texts: []recfile.Rewrite{
		{RE: regexp.MustCompile(`\((Mac OS|Linux|Windows)[^)]*\)`), With: "(recording-os)"},
		// The folder Grok Build was built in, which it names in its
		// workflows' paths, up to its sources' crates/: a folder of the
		// build machine, another on each platform.
		{RE: regexp.MustCompile(`(?:/Users/[^/]+)?/buildkite/builds/[^"]*?/crates/`), With: "/agent-build/crates/"},
	},
}

// Meta is the first line of a recording.
type Meta struct {
	Kind string `json:"kind"`
	// Name is the recording's name, its file name without Ext.
	Name string `json:"name"`
	// Agent is the agent's id in the catalogue.
	Agent string `json:"agent"`
	// Version is the agent's version it was recorded with.
	Version string `json:"version"`
	// Description says what the recording shows.
	Description string `json:"description"`
	// Mode is the engine permission mode the session ran in.
	Mode string `json:"mode,omitempty"`
}

// Recording is a parsed recording.
type Recording struct {
	Meta  Meta
	Steps []recfile.RPCStep
}

// Name is the recording of scenario by agent.
func Name(agent, scenario string) string { return agent + "_" + scenario }

//go:embed *.jsonl
var files embed.FS

var set = recfile.Set[*Recording]{FS: files, Ext: Ext, Parse: Parse, VersionOf: func(r *Recording) string { return r.Meta.Version }}

// Names lists the embedded recordings.
func Names() []string { return set.Names() }

// Load reads a recording: an embedded one by name, or a file when name has
// a path separator or ends in Ext.
func Load(name string) (*Recording, error) { return set.Load(name) }

// File is the bytes of recording name.
func File(name string) ([]byte, error) { return files.ReadFile(name + Ext) }

// Parse reads a recording from r.
func Parse(r io.Reader) (*Recording, error) {
	rec := &Recording{}
	steps, err := recfile.ParseRPC(r, &rec.Meta, KindClient, KindAgent)
	if err != nil {
		return nil, err
	}
	rec.Steps = steps
	return rec, nil
}

// AgentMessages is every message of the agent, in order.
func (r *Recording) AgentMessages() []recfile.RPCMessage { return recfile.RPCServerMessages(r.Steps) }

// Version is the version of agent its embedded recordings hold (all of
// them, TestRecordingsHoldTheirMessages): its text recording's.
func Version(agent string) string {
	rec, err := Load(Name(agent, "text"))
	if err != nil {
		return ""
	}
	return rec.Meta.Version
}

// Replacer substitutes a recording's placeholders but the ids, each value
// as the content of a JSON string (recfile.Placeholders).
func Replacer(session, dir, home, root, mcpCommand, install string) *strings.Replacer {
	return recfile.Placeholders(Session, session, Dir, dir, Home, home, Root, root, MCPCommand, mcpCommand, Install, install)
}
