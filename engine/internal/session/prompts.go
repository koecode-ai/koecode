// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The blocks of a session's system prompt about its place in KoeCode. They
// are instructions to the model, English and never localized. The
// orchestrator gets its own block (KoePrompt, koe.go) instead of a project's.

// KnowledgeNotesInPrompt is how many notes the prompt lists; beyond it the
// agent searches.
const KnowledgeNotesInPrompt = 40

// KnowledgeProceduresInPrompt is how many procedure names the prompt lists.
const KnowledgeProceduresInPrompt = 30

// KnowledgeIndex is the knowledge a session sees at launch: its project's
// entries (none without a project) and the global ones, each sorted by
// title. Loaded is false while the index is not there yet.
type KnowledgeIndex struct {
	Project []koewire.KnowledgeEntry
	Global  []koewire.KnowledgeEntry
	Loaded  bool
}

// ProjectContextPrompt is what a session of a project knows of it from its
// first message. messaging is how it writes to the other sessions
// (MessagingPrompt), "" when it cannot.
func ProjectContextPrompt(name string, root, context *string, siblingFolders []string, isMainSession bool, messaging string) string {
	lines := []string{"## Project: " + name, "", "This session belongs to the KoeCode project \"" + name + "\"."}
	if root != nil {
		lines = append(lines, "Project root folder: "+*root)
	}
	if isMainSession {
		lines = append(lines, "This is the project's main session: it lives at the project root, sees the tasks of every area, and is where the user talks about the project as a whole. The project's other sessions do parallel or specialised work.")
	}
	if len(siblingFolders) > 0 {
		lines = append(lines, "Other folders of this project (other sessions): "+strings.Join(siblingFolders, ", "))
	}
	if messaging != "" {
		lines = append(lines, messaging)
	}
	if context != nil {
		lines = append(lines, "", *context)
	}
	return strings.Join(append(lines, "", contextKeeperLine(isMainSession, messaging != "")), "\n")
}

// contextKeeperLine closes the project block: who keeps the description and
// what the session does when it learns something durable. A session with
// the KoeCode tools (it can message) changes it with project_context when
// it is the main session, and proposes the change to the main session when
// it is not; one without them tells the user.
func contextKeeperLine(isMainSession, tools bool) string {
	switch {
	case tools && isMainSession:
		return "This project description is kept by the user's orchestrator session and by this one, the project's main session. When you learn something durable that changes it, update it with the KoeCode tool project_context (read the current text first and keep it short)."
	case tools:
		return "This project description is kept by the user's orchestrator session and by the project's main session. If you learn something durable that contradicts it, propose the change to the main session with send_message."
	}
	return "This project description is maintained by the user's orchestrator session. If you learn something durable that contradicts it, mention it to the user."
}

// MessagingPrompt is how a session whose agent has caps and is of kind
// agentProvider writes to the other sessions of its engine: the KoeCode
// tools send_message and list_recipients, and for Claude Code also its own
// SendMessage, at the session's native address. "" for an agent that
// cannot (no koewire.ProviderCapabilityCrossSessionMessaging).
func MessagingPrompt(agentProvider koewire.AgentProvider, caps []koewire.ProviderCapability) string {
	if !slices.Contains(caps, koewire.ProviderCapabilityCrossSessionMessaging) {
		return ""
	}
	text := "The other running sessions of this engine, of any agent, can be reached with the KoeCode tool send_message, addressed by their KoeCode session name, project/name or id (list_recipients lists them with the form that names each one alone; the main session carries the project's name)."
	if agentProvider == koewire.AgentProviderClaudeCode {
		text += " Between Claude Code sessions SendMessage works too, at the address list_recipients gives as claude_code_address (ListAgents lists them)."
	}
	return text + " Use it to tell them about changes of yours that affect their work or to agree on a shared interface: to coordinate, not to hand them work the user did not ask for."
}

// IdentityPrompt is the first block of a session that is not Koe: who it
// is, a KoeCode session named name (of the project called project, when it
// has one), and who Koe is, another session, which it reaches with
// send_message when messaging (MessagingPrompt is not empty). The common
// prompt gives the agent no name (agenttext.SystemPrompt). The name is the
// one at the agent's start: a session renamed while it runs gets the new
// one at its next start.
func IdentityPrompt(name, project string, messaging bool) string {
	who := "You are «" + provenance.Label(name) + "», an agent session"
	if project != "" {
		who += " of the project «" + provenance.Label(project) + "»"
	}
	koe := "Koe is the user's lead manager, another KoeCode session"
	if messaging {
		koe += "; you can write to it with the KoeCode tool send_message (`to`: \"Koe\")"
	}
	return "## Who you are\n\n" + who + " in KoeCode. " + koe + "."
}

// TaskAreaPrompt is the block of a session with a task area.
func TaskAreaPrompt(area string) string {
	return "Your task area in this project is \"" + area + "\": list_tasks shows its tasks plus the general ones, and tasks you create get this area unless you pass another one."
}

// KnowledgePrompt is the knowledge base's block, appended to every session.
// idx.Project is ignored without a project. skills is how the session's
// agent gets the procedures (AgentInfo.Skills): only one that gets them as
// skills is told so, by the names it sees them under, and only one whose
// reload is a command is told that command; the others read them with the
// `knowledge` tool.
func KnowledgePrompt(hasProject, isOrchestrator bool, idx KnowledgeIndex, skills provider.SkillDelivery) string {
	ofProject := func(yes, no string) string {
		if hasProject {
			return yes
		}
		return no
	}
	lines := []string{
		"## Knowledge base",
		"",
		"KoeCode keeps a knowledge base of durable, curated knowledge: a global one shared by all projects" + ofProject(", and this project's own", "") + ". Each entry is either a procedure (how to do something that is done again and again) or a note (information worth keeping: a decision and why it was taken, history, details of a system, where something lives).",
		proceduresLine(skills, hasProject),
		"- Everything is reached with the `knowledge` tool (action list, search, read, save, delete); notes are read with it. Before asking the user how something is done, search it.",
		"- Saving is always the user's call. When a procedure or a piece of information worth keeping comes up, offer to save it and save it (action save) only if the user agrees. Never save temporary things: progress, to-dos, one-off steps.",
		"- If an entry turns out to be wrong or outdated, tell the user and offer to fix it.",
	}
	if !isOrchestrator {
		lines = append(lines, "- Global entries are written only from the Koe session: if something you learn applies beyond this project, suggest the user saves it there.")
	}
	if !idx.Loaded {
		lines = append(lines, "Use `knowledge` (action list) to see the procedures and notes available.")
		return strings.Join(lines, "\n")
	}
	type scope struct {
		wire, title string
		entries     []koewire.KnowledgeEntry
	}
	scopes := []scope{{"global", "Global knowledge", idx.Global}}
	if hasProject {
		scopes = append([]scope{{"project", "This project's knowledge", idx.Project}}, scopes...)
	}
	lines = append(lines, "")
	for _, sc := range scopes {
		var procedures, notes []koewire.KnowledgeEntry
		for _, e := range sc.entries {
			if e.Kind == koewire.KnowledgeKindProcedure {
				procedures = append(procedures, e)
			} else {
				notes = append(notes, e)
			}
		}
		lines = append(lines, fmt.Sprintf("%s: %s, %s.", sc.title, countOf(len(procedures), "procedure"), countOf(len(notes), "note")))
		if len(procedures) > 0 {
			names := make([]string, 0, KnowledgeProceduresInPrompt)
			for _, e := range procedures[:min(len(procedures), KnowledgeProceduresInPrompt)] {
				name := sc.wire + ":" + e.Slug
				if skills.Native() {
					name = skills.SkillName(sc.wire, e.Slug)
				}
				names = append(names, "`"+name+"`")
			}
			list := strings.Join(names, ", ")
			if len(procedures) > KnowledgeProceduresInPrompt {
				list += ", …"
			}
			if skills.Native() {
				lines = append(lines, "- Procedures (skills): "+list)
			} else {
				lines = append(lines, "- Procedures (scope:slug, read with `knowledge`): "+list)
			}
		}
		if len(notes) > 0 {
			lines = append(lines, "- Notes (scope:slug — when to read it):")
			for _, e := range notes[:min(len(notes), KnowledgeNotesInPrompt)] {
				lines = append(lines, "  - "+sc.wire+":"+e.Slug+" — "+e.Description)
			}
			if len(notes) > KnowledgeNotesInPrompt {
				lines = append(lines, fmt.Sprintf("  - …and %d more: use `knowledge` (list or search).", len(notes)-KnowledgeNotesInPrompt))
			}
		}
	}
	lines = append(lines, "This list is from when the session started. Entries saved later are found with `knowledge` (list or search)"+savedLater(skills))
	return strings.Join(lines, "\n")
}

// proceduresLine is the knowledge block's line on how the agent reaches
// the procedures: as its own skills, by the names it gives them, or with
// the `knowledge` tool.
func proceduresLine(skills provider.SkillDelivery, hasProject bool) string {
	if !skills.Native() {
		return "- Procedures are read with the `knowledge` tool (action read): read one when it fits the task."
	}
	if skills.Naming == provider.SkillsBare {
		return "- Procedures are available to you as skills named by their slug (`<slug>`): use them when they fit the task."
	}
	names := "`" + skills.SkillName("global", "<slug>") + "`"
	if hasProject {
		names += " and, for this project, `" + skills.SkillName("project", "<slug>") + "`"
	}
	return "- Procedures are available to you as skills named " + names + ": use them when they fit the task."
}

// savedLater ends the knowledge block's last line: what becomes of a
// procedure saved while the session runs, by how the agent gets them.
func savedLater(skills provider.SkillDelivery) string {
	switch {
	case !skills.Native():
		return "."
	case skills.Reload && skills.ReloadCommand != "":
		return "; new procedures become skills once KoeCode reloads them (`" + skills.ReloadCommand + "`)."
	case skills.Reload:
		return "; new procedures become skills once KoeCode reloads them."
	}
	return "; new procedures become skills only when the session starts again."
}

func countOf(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// promptBlocks are the blocks of rec's system prompt after the agent's own:
// who the session is (IdentityPrompt), then for a session of a project its
// context (else how to write to the other sessions) and its task area; then
// the knowledge base. Koe, whose folder its agent sees as cwd, gets its own
// block instead of a project's, and after the knowledge base its memory when
// the engine injects it: memory is then the memory's path (koeBlocks). agent
// is the session's agent in the catalogue, nil when it is not there.
func (m *Manager) promptBlocks(rec Record, agent *provider.AgentInfo, realPaths bool, cwd string) (blocks []string, memory string) {
	var koe []string
	s := rec.Session
	if s.IsOrchestrator {
		// The orchestrator's block instead of a project's.
		koe, memory = m.koeBlocks(rec, agent, cwd)
		blocks = append(blocks, koe[0])
	} else {
		project := ""
		if s.ProjectID != nil {
			if p, ok := m.Project(*s.ProjectID); ok {
				project = p.Name
			}
		}
		blocks = append(blocks, IdentityPrompt(s.Name, project, m.messagingPrompt(rec) != ""))
		if b := m.projectContextBlock(rec, realPaths); b != "" {
			blocks = append(blocks, b)
		} else if b := m.messagingPrompt(rec); b != "" {
			// Outside a project, how to write to the other sessions goes
			// alone.
			blocks = append(blocks, b)
		}
		if s.TaskArea != nil && *s.TaskArea != "" {
			blocks = append(blocks, TaskAreaPrompt(*s.TaskArea))
		}
	}
	project := knowledgeProject(rec)
	var idx KnowledgeIndex
	if m.cfg.KnowledgeIndex != nil {
		idx = m.cfg.KnowledgeIndex(project)
	}
	blocks = append(blocks, KnowledgePrompt(project != "", s.IsOrchestrator, idx, agentSkills(agent)))
	if len(koe) > 1 {
		blocks = append(blocks, koe[1:]...)
	}
	return blocks, memory
}

// projectContextBlock is rec's ProjectContextPrompt, "" for a session without
// a project, or of a project with neither context nor root folder. With
// realPaths use paths already resolved by live sessions.
func (m *Manager) projectContextBlock(rec Record, realPaths bool) string {
	if rec.Session.ProjectID == nil {
		return ""
	}
	p, ok := m.Project(*rec.Session.ProjectID)
	if !ok || p.Context == nil && p.RootDirectory == nil {
		return ""
	}
	path := filepath.Clean
	if realPaths {
		// Looking up another session's path can wait on a permission or
		// an offline volume. Only reuse resolutions from live sessions.
		resolved := map[string]string{}
		m.mu.Lock()
		for _, l := range m.live {
			resolved[filepath.Clean(l.cwd)] = l.realCwd
		}
		m.mu.Unlock()
		path = func(folder string) string {
			clean := filepath.Clean(folder)
			if real := resolved[clean]; real != "" {
				return real
			}
			return clean
		}
	}
	own := path(rec.Session.FullPath)
	seen := map[string]bool{own: true}
	var siblings []string
	for _, s := range m.Sessions() {
		if s.ProjectID == nil || ids.Norm(*s.ProjectID) != ids.Norm(p.ID) {
			continue
		}
		folder := path(s.FullPath)
		if !seen[folder] {
			seen[folder] = true
			siblings = append(siblings, folder)
		}
	}
	main := p.MainSessionID != nil && ids.Norm(*p.MainSessionID) == ids.Norm(rec.ID())
	root := p.RootDirectory
	if realPaths && root != nil {
		root = new(path(*root))
	}
	return ProjectContextPrompt(p.Name, root, p.Context, siblings, main, m.messagingPrompt(rec))
}

// messagingPrompt is MessagingPrompt for rec: by the capabilities it was
// saved with and its provider's now (a session saved by an older engine
// learns them only when it starts).
func (m *Manager) messagingPrompt(rec Record) string {
	kind := koewire.AgentProviderClaudeCode
	if rec.Session.Provider != nil && *rec.Session.Provider != "" {
		kind = *rec.Session.Provider
	}
	caps := slices.Clone(rec.Session.ProviderCapabilities)
	if p, err := m.providerOf(rec); err == nil {
		caps = append(caps, p.Capabilities()...)
	}
	return MessagingPrompt(kind, caps)
}

// RealPath is path without symbolic links, cleaned; path itself, cleaned,
// when it cannot be resolved (it does not exist yet).
func RealPath(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return filepath.Clean(path)
}

// agentSkills is how a session's agent gets the knowledge base's
// procedures (AgentInfo.Skills); without a catalogue, or for an agent not
// in it (nil), the `knowledge` tool, which every agent has.
func agentSkills(agent *provider.AgentInfo) provider.SkillDelivery {
	if agent == nil {
		return provider.SkillDelivery{}
	}
	return agent.Skills
}
