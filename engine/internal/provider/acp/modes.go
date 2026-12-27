// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"slices"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// An ACP agent offers exactly its own permission modes: the ones it announces in
// session/new, each named by the KoeWire value of the same meaning. The engine
// selects the session's mode and any required option and never answers a
// permission request by the mode.

// ModeID maps a native mode and an optional permission select value
// to one KoeWire permission mode.
type ModeID struct {
	ID              protocol.SessionModeId
	Mode            koewire.PermissionMode
	ConfigID, Value string
	// A restrictive value can be omitted only if the option itself is absent.
	Optional bool
	// PlanOnly maps a worker mode that is not an interactive permission preset.
	PlanOnly bool
}

// sharedModeIDs are the ACP mode ids KoeCode knows and the KoeWire mode each one
// is, in the order a session tries them, for every agent without ids of its
// own (ownModeIDs). autoMode is not here: an agent's Auto is its own
// (Agent.Auto), whose kind must be known. KoeWire's PermissionMode is closed, so
// an id outside the agent's table cannot be offered: it is logged.
var sharedModeIDs = []ModeID{
	{ID: "default", Mode: koewire.PermissionModeDefault},
	{ID: "plan", Mode: koewire.PermissionModePlan},
	{ID: "autoEdit", Mode: koewire.PermissionModeAcceptEdits},
	{ID: "auto_edit", Mode: koewire.PermissionModeAcceptEdits},
	{ID: "auto-edit", Mode: koewire.PermissionModeAcceptEdits},
	{ID: "acceptEdits", Mode: koewire.PermissionModeAcceptEdits},
	{ID: "yolo", Mode: koewire.PermissionModeBypassPermissions},
	{ID: "bypassPermissions", Mode: koewire.PermissionModeBypassPermissions},
}

const copilotMode = "https://agentclientprotocol.com/protocol/session-modes#"

// ownModeIDs are the mode ids of the agents whose ids mean other modes than
// the shared table's, by the name of their executable: their table
// replaces it, so an id of theirs the table leaves out is not offered (or
// is their Auto, in autos). Each one is read from the agent's own source,
// where its ACP server builds the modes of session/new:
//   - Goose's auto runs everything without asking, approve asks for
//     every tool (smart_approve, which a model judges, is its Auto);
//   - Mistral Vibe's ask, accept-edits and auto-approve (smart-approve, a
//     classifier, is its Auto);
//   - Kimi Code's auto runs everything but what its deny rules refuse
//     (its yolo, which allows routine actions by its rules and asks for
//     sensitive ones, is its Auto);
//   - Cline's act is its mode that works, asking as its settings say.
//   - Antigravity exposes its worker mode as Automatic after discovery.
//   - Copilot shares #agent between manual and unrestricted sessions.
var ownModeIDs = map[string][]ModeID{
	// Unified Grok advertises task modes, not approval policies.
	"grok": {{ID: "default", Mode: koewire.PermissionModeDefault}},
	"agy": {
		{ID: "accept-edits", Mode: koewire.PermissionModeAcceptEdits},
		{ID: "default", Mode: koewire.PermissionModeDefault},
		{ID: "auto", Mode: koewire.PermissionModeBypassPermissions, PlanOnly: true},
		{ID: "plan", Mode: koewire.PermissionModePlan},
	},
	"copilot": {
		{ID: copilotMode + "agent", Mode: koewire.PermissionModeDefault, ConfigID: "allow_all", Value: "off", Optional: true},
		{ID: copilotMode + "agent", Mode: koewire.PermissionModeBypassPermissions, ConfigID: "allow_all", Value: "on"},
		{ID: copilotMode + "plan", Mode: koewire.PermissionModePlan, ConfigID: "allow_all", Value: "off", Optional: true},
	},
	"goose": {
		{ID: "approve", Mode: koewire.PermissionModeDefault},
		{ID: "auto", Mode: koewire.PermissionModeBypassPermissions},
	},
	"vibe-acp": {
		{ID: "ask", Mode: koewire.PermissionModeDefault},
		{ID: "accept-edits", Mode: koewire.PermissionModeAcceptEdits},
		{ID: "auto-approve", Mode: koewire.PermissionModeBypassPermissions},
	},
	"kimi": {
		{ID: "default", Mode: koewire.PermissionModeDefault},
		{ID: "plan", Mode: koewire.PermissionModePlan},
		{ID: "auto", Mode: koewire.PermissionModeBypassPermissions},
	},
	"cline": {
		{ID: "act", Mode: koewire.PermissionModeDefault},
		{ID: "plan", Mode: koewire.PermissionModePlan},
	},
}

// agentModeIDs are the mode ids of an agent run by command: its own
// (ownModeIDs), or nil for the shared table.
func agentModeIDs(command string) []ModeID {
	return slices.Clone(ownModeIDs[executableName(command)])
}

// modeTable is the agent's mode ids: its own, or the shared table.
func (a Agent) modeTable() []ModeID {
	if a.ModeIDs != nil {
		return a.ModeIDs
	}
	return sharedModeIDs
}

// knownModes are the modes of the agents KoeCode knows, by the name of
// their executable, before one of their sessions announced its own: Gemini
// CLI's default, autoEdit and yolo; Qwen Code's plan, default, auto-edit
// and yolo (and its auto, in autos). Every agent offers default; one with
// an Auto of its own (autos) offers autoMode too.
var knownModes = map[string][]koewire.PermissionMode{
	"copilot": {koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions},
	"gemini":  {koewire.PermissionModeAcceptEdits, koewire.PermissionModeBypassPermissions},
	"qwen":    {koewire.PermissionModePlan, koewire.PermissionModeAcceptEdits, koewire.PermissionModeBypassPermissions},
	// The agents with mode ids of their own (ownModeIDs): the modes of
	// their table.
	"goose":    {koewire.PermissionModeBypassPermissions},
	"vibe-acp": {koewire.PermissionModeAcceptEdits, koewire.PermissionModeBypassPermissions},
	"kimi":     {koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions},
	"cline":    {koewire.PermissionModePlan},
}

// ordered are modes in KoeWire's order (provider.AllPermissionModes), each
// once, default always among them.
func ordered(modes []koewire.PermissionMode) []koewire.PermissionMode {
	out := []koewire.PermissionMode{}
	for _, m := range provider.AllPermissionModes() {
		if m == koewire.PermissionModeDefault || slices.Contains(modes, m) {
			out = append(out, m)
		}
	}
	return out
}

// agentModes are the modes an agent run by command offers before any of
// its sessions announced them: default, knownModes, and autoMode when it
// has an Auto of its own.
func agentModes(command string) []koewire.PermissionMode {
	modes := slices.Clone(knownModes[executableName(command)])
	if agentAuto(command).native() {
		modes = append(modes, provider.PermissionModeAuto)
	}
	return ordered(modes)
}

// announcedModes are the modes agent a offers by the modes it announced
// (nil: it announces none) and its own Auto, and the announced ids KoeCode
// does not know.
func (a Agent) announcedModes(state *protocol.SessionModeState, options []protocol.SessionConfigOption) (modes []koewire.PermissionMode, unknown []protocol.SessionModeId) {
	if len(a.Auto.Args) > 0 {
		modes = append(modes, provider.PermissionModeAuto)
	}
	if state != nil {
		for _, m := range state.AvailableModes {
			switch _, ok := a.modeOf(m.ID); {
			case ok:
				for _, entry := range a.modeTable() {
					if entry.ID == m.ID && entry.available(options) {
						modes = append(modes, entry.Mode)
					}
				}
			case slices.Contains(a.Auto.Modes, m.ID):
				modes = append(modes, provider.PermissionModeAuto)
			default:
				unknown = append(unknown, m.ID)
			}
		}
	}
	return ordered(modes), unknown
}

// modeOf is the KoeWire mode of agent a's ACP mode id.
func (a Agent) modeOf(id protocol.SessionModeId) (koewire.PermissionMode, bool) {
	for _, m := range a.modeTable() {
		if m.ID == id {
			return m.Mode, true
		}
	}
	return "", false
}

// selections returns complete mappings in preference order. Several
// permission modes can share the same base id.
func (a Agent) selections(mode koewire.PermissionMode) []ModeID {
	if mode == "" {
		mode = koewire.PermissionModeDefault
	}
	var entries []ModeID
	if mode == provider.PermissionModeAuto {
		if a.ID == "antigravity" {
			return []ModeID{{ID: workerMode(a.ModeIDs).ID, Mode: mode}}
		}
		for _, id := range a.Auto.Modes {
			entries = append(entries, ModeID{ID: id, Mode: mode})
		}
		return entries
	}
	for _, m := range a.modeTable() {
		if m.Mode == mode {
			entries = append(entries, m)
		}
	}
	return entries
}

// Find the exact option even when several share a category. An announced
// but unreadable option cannot be treated as absent.
func (m ModeID) option(options []protocol.SessionConfigOption) (modelConfig, bool) {
	if m.ConfigID == "" {
		return modelConfig{}, false
	}
	for _, o := range options {
		var key struct{ ID string }
		if json.Unmarshal(o.Raw, &key) == nil && key.ID == m.ConfigID {
			opt, _ := selectOption([]protocol.SessionConfigOption{o}, "permissions")
			return opt, true
		}
	}
	return modelConfig{}, false
}

func (m ModeID) available(options []protocol.SessionConfigOption) bool {
	if m.ConfigID == "" {
		return true
	}
	opt, present := m.option(options)
	if !present {
		return m.Optional
	}
	return opt.offers(m.Value)
}

// offeredModes is shared by the catalogue and live switches. A refusal
// overrides the original announcement for the rest of this conversation.
func (a Agent) offeredModes(opened sessionOpened) ([]koewire.PermissionMode, []protocol.SessionModeId) {
	modes, unknown := a.announcedModes(opened.modes, opened.options)
	if opened.bypassRejected {
		modes = slices.DeleteFunc(modes, func(mode koewire.PermissionMode) bool { return mode == koewire.PermissionModeBypassPermissions })
	}
	return modes, unknown
}

// workerMode is the native mode required by a plan worker when the
// agent does not offer a general interactive bypass.
func workerMode(table []ModeID) ModeID {
	for _, m := range table {
		if m.PlanOnly {
			return m
		}
	}
	return ModeID{}
}

func interactiveModes(agentID string, table []ModeID, modes []koewire.PermissionMode) []koewire.PermissionMode {
	if worker := workerMode(table); worker.ID != "" {
		// Only Antigravity names its unattended mode Automatic in chat.
		if agentID == "antigravity" {
			if i := slices.Index(modes, worker.Mode); i >= 0 {
				modes[i] = provider.PermissionModeAuto
				return ordered(modes)
			}
		}
		return slices.DeleteFunc(modes, func(mode koewire.PermissionMode) bool { return mode == worker.Mode })
	}
	return modes
}
