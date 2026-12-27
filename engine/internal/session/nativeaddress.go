// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Claude Code's own messaging between sessions (SendMessage, ListAgents)
// goes by the --name each session was launched with, among every Claude
// Code of the machine, whatever engine launched it. So the engine launches
// its sessions with their name qualified by its tag (Config.EngineTag,
// provider.NativeAddress), remembers which address it gave each session,
// and lets a SendMessage through only when it names one of its own Claude
// Code sessions by that address, or a subagent of the very session that
// sends it, which never leaves that session (nativeToolUse).

// sendMessageTool is Claude Code's tool of messages between sessions.
const sendMessageTool = "SendMessage"

// nativeAddresses are the addresses the engine launched its sessions with.
type nativeAddresses struct {
	mu sync.Mutex
	// byAddress maps an address to the session's id; byID the other way.
	byAddress map[string]string
	byID      map[string]string
}

func (a *nativeAddresses) set(id, address string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byAddress == nil {
		a.byAddress, a.byID = map[string]string{}, map[string]string{}
	}
	if old, ok := a.byID[id]; ok && a.byAddress[old] == id {
		delete(a.byAddress, old)
	}
	a.byID[id] = address
	a.byAddress[address] = id
}

func (a *nativeAddresses) address(id string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.byID[id]
	return s, ok
}

func (a *nativeAddresses) session(address string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.byAddress[address]
	return id, ok
}

// isClaudeCode tells whether s is a Claude Code agent session, the only
// ones with a native address.
func isClaudeCode(s koewire.Session) bool {
	if s.Kind != "" && s.Kind != koewire.SessionKindAgent {
		return false
	}
	return s.Provider == nil || *s.Provider == koewire.AgentProviderClaudeCode
}

// launchAddress is the native address rec's agent is launched with, which
// the engine remembers from now on: it counts until the next launch, so a
// rename shows from then on.
// Two sessions never share one: a name another running Claude Code
// session of the engine was launched with gets a short piece of the id
// («api-1a2b@tag»).
func (m *Manager) launchAddress(rec Record) string {
	id := ids.Norm(rec.ID())
	address := provider.NativeAddress(rec.Session.Name, m.cfg.EngineTag)
	if !isClaudeCode(rec.Session) {
		return address
	}
	if holder, ok := m.addresses.session(address); ok && holder != id && m.launchedClaude(holder) {
		address = provider.NativeAddress(rec.Session.Name+"-"+strings.ReplaceAll(id, "-", "")[:4], m.cfg.EngineTag)
	}
	m.addresses.set(id, address)
	return address
}

// launchedClaude tells whether the session id is a Claude Code session
// that runs now.
func (m *Manager) launchedClaude(id string) bool {
	s, ok := m.Session(id)
	return ok && isClaudeCode(s) && s.Status != koewire.SessionStatusStopped
}

// NativeAddress is the address of s in Claude Code's own messaging: the
// one its agent was launched with, or the one it would get now when it has
// not been launched in this run. "" for a session of another agent.
func (m *Manager) NativeAddress(s koewire.Session) string {
	if !isClaudeCode(s) {
		return ""
	}
	if a, ok := m.addresses.address(ids.Norm(s.ID)); ok {
		return a
	}
	return provider.NativeAddress(s.Name, m.cfg.EngineTag)
}

// nativeSender is the KoeCode name of the sender of a message that came by
// Claude Code's own channel, which names it by its address: the current
// name of the session launched with it, the address without this engine's
// tag for one launched in an earlier run, else source as it came.
func (m *Manager) nativeSender(source string) string {
	if source == "" {
		return ""
	}
	if id, ok := m.addresses.session(source); ok {
		if s, ok := m.Session(id); ok {
			return s.Name
		}
	}
	return m.stripEngineTag(source)
}

// stripEngineTag is name without this engine's tag («@tag», in any case),
// or one it had before (Config.FormerEngineTags), or name as it is when it
// has none.
func (m *Manager) stripEngineTag(name string) string {
	for _, tag := range append([]string{m.cfg.EngineTag}, m.cfg.FormerEngineTags...) {
		suffix := provider.AddressSeparator + tag
		if tag != "" && len(name) > len(suffix) && strings.EqualFold(name[len(name)-len(suffix):], suffix) {
			return name[:len(name)-len(suffix)]
		}
	}
	return name
}

// nativeToolUse is the engine's PreToolUse rule: a SendMessage goes
// through only to a Claude Code session of this engine written with its
// native address, or to a subagent of the sending session itself
// (ownSubagent), Koe's too: Claude Code delivers that one inside the
// session, to an agent it launched. Any other recipient is denied with the reason, which
// tells the agent how to write to it when it is a session of the engine;
// so is a SendMessage with no recipient. Koe never writes to a session of
// its engine by SendMessage: what it sends goes by send_message, as the
// user's word. Nor does any session write to Koe by it: send_message
// quotes a session's message for Koe as data, and its queue, pause and
// limits apply. Every other tool is allowed.
func (m *Manager) nativeToolUse(sessionID string, req provider.ToolRequest) provider.ToolDecision {
	if req.Tool != sendMessageTool {
		return provider.ToolDecision{}
	}
	in := provider.JSONObject(req.Input)
	to, _ := in["to"].(string)
	to = strings.TrimSpace(to)
	if to == "" || to == "*" {
		return provider.ToolDecision{Deny: true, Reason: "KoeCode: SendMessage goes to one session of this KoeCode engine, named in `to` by its exact address. " +
			"The koecode tool list_recipients gives the sessions you can write to."}
	}
	if m.ownSubagent(sessionID, to) {
		return provider.ToolDecision{}
	}
	if sender, ok := m.Session(sessionID); ok && IsKoe(sender) {
		if target, ok := m.nativeTarget(to); ok {
			return provider.ToolDecision{Deny: true, Reason: koeNativeDenial(RecipientAddress(m.Sessions(), m, target))}
		}
	}
	if target, ok := m.nativeTarget(to); ok && IsKoe(target) {
		return provider.ToolDecision{Deny: true, Reason: toKoeNativeDenial}
	}
	if _, ok := m.NativeRecipient(to); ok {
		return provider.ToolDecision{}
	}
	return provider.ToolDecision{Deny: true, Reason: m.nativeDenial(sessionID, to)}
}

// ownSubagent tells whether agentID is a subagent of the session
// sessionID, as the engine saw it start (Claude Code's SubagentStart): one
// that runs now (ActiveSubagentIDs), or one that ended whose card the
// session's chat record still holds (its latest DefaultChatLimit items of
// this run), which SendMessage resumes. Never by the form of the id: an id
// the engine did not see start in that session is not its subagent.
func (m *Manager) ownSubagent(sessionID, agentID string) bool {
	s, ok := m.Session(sessionID)
	if !ok || agentID == "" {
		return false
	}
	if slices.Contains(s.ActiveSubagentIDs, agentID) {
		return true
	}
	it, ok := m.chat.item(ids.Norm(s.ID), agentID)
	return ok && it.Kind == koewire.ChatItemKindSubagent && it.Subagent != nil && it.Subagent.AgentID == agentID
}

// subagentOwner is the session of this engine whose subagent agentID is,
// running or with its card in the chat record.
func (m *Manager) subagentOwner(agentID string) (koewire.Session, bool) {
	for _, s := range m.Sessions() {
		if m.ownSubagent(s.ID, agentID) {
			return s, true
		}
	}
	return koewire.Session{}, false
}

// koeNativeDenial is why Koe's SendMessage to the session of this engine
// whose send_message address is to is denied. In English, like every
// text for the models.
func koeNativeDenial(to string) string {
	return fmt.Sprintf("KoeCode: Koe writes to the sessions of this KoeCode engine only with the koecode tool send_message (to: %q), "+
		"which delivers your message as the user's word and records it in the user's log. SendMessage is not used for them.", to)
}

// toKoeNativeDenial is why a session's SendMessage to Koe is denied.
const toKoeNativeDenial = "KoeCode: write to Koe with the koecode tool send_message (to: \"Koe\"). SendMessage does not reach Koe."

// nativeTarget is the one session of this engine a SendMessage's to
// names: by its native address, or by the name, project/name or id the
// address stands for.
func (m *Manager) nativeTarget(to string) (koewire.Session, bool) {
	if s, ok := m.NativeRecipient(to); ok {
		return s, true
	}
	res := ResolveRecipient(m.Sessions(), m, m.nativeName(to))
	return res.Session, res.Found
}

// nativeName is the KoeCode name a SendMessage's to stands for: the
// session id of a native address, else to without «@» and without this
// engine's tag.
func (m *Manager) nativeName(to string) string {
	name := strings.TrimPrefix(strings.TrimSpace(to), "@")
	if id, ok := m.addresses.session(name); ok {
		return id
	}
	return m.stripEngineTag(name)
}

// NativeRecipient is the session a SendMessage to to reaches: a Claude
// Code session of this engine named by its exact native address, the only
// SendMessage nativeToolUse lets through. False for any other to (a bare
// name, another engine's address), which the guard denies.
func (m *Manager) NativeRecipient(to string) (koewire.Session, bool) {
	to = strings.TrimSpace(to)
	id, ok := m.addresses.session(to)
	if !ok {
		return koewire.Session{}, false
	}
	s, ok := m.Session(id)
	if !ok || !isClaudeCode(s) || m.NativeAddress(s) != to {
		return koewire.Session{}, false
	}
	return s, true
}

// nativeDenial is why a SendMessage to to is denied, and what to do
// instead. In English, like every text for the models.
func (m *Manager) nativeDenial(sessionID, to string) string {
	name := m.nativeName(to)
	sessions := m.Sessions()
	res := ResolveRecipient(sessions, m, name)
	switch {
	case res.Found && ids.Norm(res.Session.ID) == ids.Norm(sessionID):
		return "KoeCode: «" + to + "» is this session itself."
	case res.Found && isClaudeCode(res.Session):
		return fmt.Sprintf("KoeCode: write to the session «%s» of this KoeCode engine with its exact address «%s», "+
			"or use the koecode tool send_message.", res.Session.Name, m.NativeAddress(res.Session))
	case res.Found:
		return fmt.Sprintf("KoeCode: «%s» is not a Claude Code session, so SendMessage cannot reach it: "+
			"write to it with the koecode tool send_message (to: %q).", res.Session.Name, RecipientAddress(sessions, m, res.Session))
	case len(res.Candidates) > 0:
		forms := make([]string, 0, len(res.Candidates))
		for _, c := range res.Candidates {
			form := c.Address
			if s, ok := m.Session(c.ID); ok && isClaudeCode(s) {
				form += " (SendMessage address «" + m.NativeAddress(s) + "»)"
			}
			forms = append(forms, form)
		}
		return "KoeCode: «" + to + "» names several sessions of this KoeCode engine; name one of them: " + strings.Join(forms, ", ") + "."
	}
	if owner, ok := m.subagentOwner(to); ok {
		return "KoeCode: «" + to + "» is a subagent of the session «" + owner.Name + "», not of this one: SendMessage reaches only your own subagents and this engine's Claude Code sessions. " +
			"To ask it something, write to that session with the koecode tool send_message."
	}
	return "KoeCode: «" + to + "» is not a session of this KoeCode engine nor a subagent of this session, and SendMessage only goes to this engine's Claude Code sessions and to your own subagents. " +
		"The koecode tool list_recipients gives the sessions you can write to."
}
