// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe, the orchestrator: a session of
// the engine with role orchestrator, outside projects, in its own folder,
// with the orchestrator's prompt and the orchestrator's MCP tools. The engine
// has at most one.

// KoeName is Koe's session name, the same in every language.
const KoeName = "Koe"

// DefaultKoeFolder is Koe's folder under the home.
const DefaultKoeFolder = "KoeCode/Koe"

// KoeMemoryFile is Koe's long-term memory in its folder, which the engine
// writes once from KoeMemoryTemplate and never overwrites.
const KoeMemoryFile = "CLAUDE.md"

// KoeMemoryTemplate is what a new Koe's memory file holds.
const KoeMemoryTemplate = "# Koe's memory\n\n" +
	"Long-term memory of Koe, the KoeCode orchestrator. Loaded automatically in every conversation and " +
	"maintained by Koe itself. Only what spans projects lives here: knowledge about each " +
	"project lives in that project's context (list_projects), and live status is read from the sessions.\n\n" +
	"## Priorities\n\n" +
	"_None recorded yet._\n\n" +
	"## Preferences and ways of working\n\n" +
	"_None recorded yet._"

// NeverDelegable is what Koe never does alone, in any mode: only the user,
// in the session itself. It is the one source of that list, injected into
// Koe's prompt (KoePrompt).
const NeverDelegable = "answering permission prompts, signing anything, pushing to a public repository, release tags, force-pushing to a default branch, publishing or releasing, app stores, deploys and production systems, sending email or messages, spending money or launching expensive AI work, and product decisions (scope, pricing, what the product does)"

//go:embed orchestrator_prompt.txt
var orchestratorPromptText string

// The slots of the prompt's text (KoePrompt).
const (
	// neverDelegableSlot is where NeverDelegable goes.
	neverDelegableSlot = "{{NEVER_DELEGABLE}}"
	// memoryPathSlot is the path of Koe's memory (KoeMemoryFile).
	memoryPathSlot = "{{MEMORY_PATH}}"
	// memoryLoadSlot is how the memory reaches Koe.
	memoryLoadSlot = "{{MEMORY_LOAD}}"
)

// KoePromptFor is what of Koe's prompt depends on its agent.
type KoePromptFor struct {
	// Agent is the kind of Koe's agent. The text is the same for every
	// agent: it names no agent's own tools.
	Agent koewire.AgentProvider
	// Memory is the path of Koe's memory file.
	Memory string
	// MemoryInjected: the agent does not load the file on its own, and
	// the engine puts its content in the prompt (KoeMemoryPrompt).
	MemoryInjected bool
}

// KoePrompt is the block Koe's system prompt carries on top of the common
// one: one text for every agent (orchestrator_prompt.txt), with
// NeverDelegable, the memory's path and the few words that depend on the
// agent in their places. It never names a tool or mechanism the agent
// lacks: no agent's own tools, only KoeCode's.
func KoePrompt(f KoePromptFor) string {
	load := "and is loaded automatically in every conversation"
	if f.MemoryInjected {
		load = "and KoeCode gives you its content at the start of every conversation (\"Your memory\", below); what you write there counts from the next one"
	}
	return strings.NewReplacer(
		neverDelegableSlot, NeverDelegable,
		memoryPathSlot, f.Memory,
		memoryLoadSlot, load,
	).Replace(orchestratorPromptText)
}

// KoeMemoryPrompt is the block with the content of Koe's memory at path,
// for an agent that does not load it on its own; "" when it is empty.
func KoeMemoryPrompt(path, content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return ""
	}
	return "## Your memory (" + path + ")\n\n" + content
}

// koeMemory is how Koe's memory reaches rec (Koe), whose folder is cwd as
// its agent sees it: the file's path, and whether the engine injects it
// because the agent does not load it on its own. An agent loads it when
// its instruction file is KoeMemoryFile (Claude Code); agent is Koe's in
// the catalogue, and without it (nil) only Claude Code does.
func (m *Manager) koeMemory(rec Record, agent *provider.AgentInfo, cwd string) (path string, injected bool) {
	path = filepath.Join(cwd, KoeMemoryFile)
	if agent != nil {
		return path, agent.Instructions() != KoeMemoryFile
	}
	return path, m.kindOf(rec) != koewire.AgentProviderClaudeCode
}

// koeBlocks are Koe's own blocks of its system prompt: KoePrompt for its
// agent, then, when the engine injects it, its memory's content
// (KoeMemoryPrompt; nothing when the file cannot be read). injected is
// the memory's path when the engine injects it, else "".
func (m *Manager) koeBlocks(rec Record, agent *provider.AgentInfo, cwd string) (blocks []string, injected string) {
	path, inject := m.koeMemory(rec, agent, cwd)
	blocks = []string{KoePrompt(KoePromptFor{Agent: m.kindOf(rec), Memory: path, MemoryInjected: inject})}
	if !inject {
		return blocks, ""
	}
	data, err := readKoeMemory(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		m.cfg.Log.Warn("Koe's memory not read", "path", path, "err", err)
	}
	if b := KoeMemoryPrompt(path, string(data)); b != "" {
		blocks = append(blocks, b)
	}
	return blocks, path
}

// MaxKoeMemory is the most of Koe's memory file the engine injects.
const MaxKoeMemory = 256 << 10

// errKoeMemoryNotFile is a memory path that is no regular file of its own.
var errKoeMemoryNotFile = errors.New("session: Koe's memory is not a regular file (a link, a device or a pipe)")

// readKoeMemory reads Koe's memory file, at most MaxKoeMemory bytes, only
// when it is a regular file and not a link: any agent may write in Koe's
// folder, and a link to a key would put it in Koe's prompt, sent to the
// model's provider; one to a device or a pipe would hang the engine.
func readKoeMemory(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errKoeMemoryNotFile
	}
	f, err := os.Open(path) //nolint:gosec // Koe's own memory, in its folder
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// The file opened is the one checked (not swapped for a link since).
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		return nil, errKoeMemoryNotFile
	}
	return io.ReadAll(io.LimitReader(f, MaxKoeMemory))
}

// ErrOrchestratorExists is a second orchestrator: the engine has one.
var ErrOrchestratorExists = errors.New("session: the engine already has its orchestrator (Koe)")

// KoePermissionMode is the only permission mode Koe runs in, in every Koe
// mode: its agent's own auto mode, which judges each action (Claude Code's
// --permission-mode auto). Koe's record is saved with it, and nothing may
// change it (ErrKoePermissionMode).
const KoePermissionMode = koewire.PermissionModeAutoMode

// ErrKoePermissionMode is the refusal of a change of Koe's permission mode
// to another value than KoePermissionMode (texts.KoePermissionModeFixed in
// KoeWire).
var ErrKoePermissionMode = errors.New("session: Koe's permission mode is fixed: it always runs in its agent's auto mode")

// koeModeRefused is the refusal when rec is Koe saved with another
// permission mode than KoePermissionMode; nil otherwise.
func koeModeRefused(rec Record) error {
	if rec.Session.IsOrchestrator && rec.PermissionMode != KoePermissionMode {
		return ErrKoePermissionMode
	}
	return nil
}

// ErrKoeFolder is a folder for Koe that is not absolute nor under ~/.
var ErrKoeFolder = errors.New("session: Koe's folder must be absolute or start with ~/")

// roleOrchestrator is the role Koe's Session carries; the others carry none
// (absent is standard).
var roleOrchestrator = koewire.SessionRoleOrchestrator

// Orchestrator is Koe's session, when the engine has one.
func (m *Manager) Orchestrator() (koewire.Session, bool) {
	for _, s := range m.Sessions() {
		if s.IsOrchestrator {
			return s, true
		}
	}
	return koewire.Session{}, false
}

// IsOrchestrator reports whether id is Koe.
func (m *Manager) IsOrchestrator(id string) bool {
	s, ok := m.Session(id)
	return ok && s.IsOrchestrator
}

// KoeFolder is the folder of a new Koe: dir, absolute or under "~/", or
// Config.KoeDir when dir is empty, or ~/KoeCode/Koe.
func (m *Manager) KoeFolder(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		dir = m.cfg.KoeDir
	}
	home := m.cfg.Home
	if home == "" || dir == "" || strings.HasPrefix(dir, "~") {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if home == "" {
			home = h
		}
	}
	switch {
	case dir == "":
		return filepath.Join(home, filepath.FromSlash(DefaultKoeFolder)), nil
	case dir == "~":
		return home, nil
	case len(dir) > 1 && dir[0] == '~' && os.IsPathSeparator(dir[1]):
		return filepath.Join(home, dir[2:]), nil
	case filepath.IsAbs(dir):
		return filepath.Clean(dir), nil
	}
	return "", fmt.Errorf("%w: %q", ErrKoeFolder, dir)
}

// EnsureKoe is Koe: the one the engine has (created false), or a new one in
// dir (KoeFolder) whose agent starts. A new Koe runs on Koe's agent
// (newKoeAgent): when it cannot, or no agent can, the error is a
// *KoeAgentError and nothing is created. The Koe the engine has comes
// with a *KoeAgentError when its agent is no longer available. The folder is created when
// missing, with the memory template when it has no CLAUDE.md. A new Koe
// whose agent fails to start is still returned, with the error.
func (m *Manager) EnsureKoe(ctx context.Context, dir string) (rec Record, created bool, err error) {
	if s, ok := m.Orchestrator(); ok {
		if err := m.SettleKoeAgent(); err != nil {
			m.cfg.Log.Warn("Koe's agent not saved", "err", err)
		}
		r, _ := m.store.Session(s.ID)
		// Koe on an agent no longer available does not start: the error
		// names the agent and why, and Koe stays on it.
		return r, false, m.koeStartError(ctx, r)
	}
	folder, err := m.KoeFolder(dir)
	if err != nil {
		return Record{}, false, err
	}
	agent, err := m.newKoeAgent(ctx)
	if err != nil {
		return Record{}, false, err
	}
	if err := bootstrapKoeFolder(folder); err != nil {
		return Record{}, false, err
	}
	req := CreateRequest{Name: KoeName, Cwd: folder, Orchestrator: true, Agent: agent}
	if agent == "" && m.HasProvider(koewire.AgentProviderClaudeCode) {
		// Without a catalogue, Koe runs Claude Code when the engine has it.
		req.Provider = koewire.AgentProviderClaudeCode
	}
	rec, err = m.Create(ctx, req)
	if errors.Is(err, ErrOrchestratorExists) {
		// Another call made it first: that one is Koe.
		if s, ok := m.Orchestrator(); ok {
			r, _ := m.store.Session(s.ID)
			return r, false, nil
		}
	}
	return rec, rec.ID() != "", err
}

// bootstrapKoeFolder makes Koe's folder, and CLAUDE.md only when missing (the
// memory outlives Koe).
func bootstrapKoeFolder(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // Koe's folder, as the Mac app creates it
		return err
	}
	memory := filepath.Join(dir, KoeMemoryFile)
	if _, err := os.Lstat(memory); err == nil || !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	f, err := os.OpenFile(memory, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // Koe's CLAUDE.md, as the Mac app creates it
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return err
	}
	_, err = f.WriteString(KoeMemoryTemplate)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// koeMCP is the `koecode` MCP server of Koe: the engine's, with
// KOECODE_SESSION_ROLE=orchestrator in its environment. The variable only
// filters what `koecode mcp` lists; the engine decides the role by ancestry.
func koeMCP(s *provider.MCPServer) *provider.MCPServer {
	return s.WithEnv(catalog.RoleEnv, string(catalog.RoleOrchestrator))
}

// oneOrchestrator keeps one orchestrator in reg, the first (the oldest),
// and makes the others standard sessions: the registry of an older engine,
// or one edited by hand, may hold two. Koe saved with another permission
// mode (an older engine launched it with the user's) is normalized to
// KoePermissionMode. It reports whether it changed reg.
func oneOrchestrator(reg *Registry) bool {
	first := -1
	for i, r := range reg.Sessions {
		if !r.Session.IsOrchestrator {
			continue
		}
		if first < 0 || r.CreatedAt.Before(reg.Sessions[first].CreatedAt) {
			first = i
		}
	}
	changed := false
	for i := range reg.Sessions {
		s := &reg.Sessions[i].Session
		if s.IsOrchestrator && i != first {
			s.IsOrchestrator = false
			changed = true
		}
		if s.IsOrchestrator && s.ProjectID != nil {
			// Koe lives outside projects.
			s.ProjectID = nil
			changed = true
		}
		if s.IsOrchestrator && reg.Sessions[i].PermissionMode != KoePermissionMode {
			reg.Sessions[i].PermissionMode = KoePermissionMode
			changed = true
		}
	}
	return changed
}

// KoeAgent is the catalogue's description of Koe's agent. While there is
// no Koe it is the agent the next one gets: the saved one, else the one
// newKoeAgent would choose, else Claude Code, the default, so that a fresh
// engine can turn Manager on before Koe ever ran. ok false without a
// catalogue, or when the agent is not in it.
func (m *Manager) KoeAgent(ctx context.Context) (provider.AgentInfo, bool) {
	if m.cfg.Agents == nil {
		return provider.AgentInfo{}, false
	}
	koe, ok := m.Orchestrator()
	if !ok {
		// No Koe yet: the agent the next one gets.
		id := m.SavedKoeAgent()
		if id == "" {
			id = m.chooseKoeAgent(ctx)
		}
		if id == "" {
			id = string(koewire.AgentProviderClaudeCode)
		}
		return provider.LookupAgent(ctx, m.cfg.Agents, id)
	}
	return provider.LookupAgent(ctx, m.cfg.Agents, m.agentID(Record{Session: koe}))
}
