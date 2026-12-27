// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Koe's agent: the agent of the catalogue Koe runs on, a setting of the
// engine kept next to «Pause Koe» (Config.KoeAgentSetting). Koe's guard is
// its agent's own auto mode, so only an agent whose auto mode judges each
// action (a classifier) may run Koe, and it also needs KoeCode's MCP tools
// and to resume a conversation (KoeFits). A new Koe takes the saved agent,
// else Claude Code, else the engine's rule for the agent of a new session
// among the ones that can; the engine never moves Koe to another agent by
// itself.

// KoeAgentSetting keeps the catalogue id of Koe's agent (the autonomy
// store's koe_agent).
type KoeAgentSetting interface {
	// KoeAgent is the saved id; "" when none is.
	KoeAgent() string
	// SetKoeAgent saves id.
	SetKoeAgent(id string) error
}

// KoeAgentState is whether an agent of the catalogue can run Koe here.
type KoeAgentState string

const (
	// KoeAgentAvailable: it can run Koe now.
	KoeAgentAvailable KoeAgentState = "available"
	// KoeAgentNotInstalled: it could, but the engine cannot run it here
	// (its CLI is not found, or the engine has no provider of its kind).
	KoeAgentNotInstalled KoeAgentState = "not_installed"
	// KoeAgentSignedOut: it could, but it asked the user to sign in.
	KoeAgentSignedOut KoeAgentState = "signed_out"
	// KoeAgentNotEligible: it cannot run Koe at all: no auto mode that
	// judges each action, no MCP tools or no resume.
	KoeAgentNotEligible KoeAgentState = "not_eligible"
	// KoeAgentUnknown: the catalogue has no agent with that id.
	KoeAgentUnknown KoeAgentState = "unknown"
)

// KoeFits reports whether the agent can run Koe at all, wherever it is
// installed (KoeRefusal is nil): the one rule of Koe's agent, which Manager
// also follows.
func KoeFits(info provider.AgentInfo) bool { return KoeRefusal(info) == nil }

// KoeRefusal is why the agent cannot run Koe at all, nil when it can:
// Koe needs KoeCode's MCP tools, resuming a conversation, and an auto mode
// that judges each action (Koe's guard); an auto mode by sandbox or by
// fixed rules says so.
func KoeRefusal(info provider.AgentInfo) *koewire.Text {
	if info.MCP && info.AutoKind == provider.AutoClassifier && slices.Contains(info.Capabilities, koewire.ProviderCapabilityResume) {
		return nil
	}
	name := info.Name
	if name == "" {
		name = info.ID
	}
	t := notEligibleText(name, info.AutoKind)
	return &t
}

// notEligibleText is why the agent name, whose auto mode is of kind, cannot
// run Koe.
func notEligibleText(name string, kind provider.AutoKind) koewire.Text {
	switch kind {
	case provider.AutoSandbox:
		return texts.KoeAgentAutoModeSandbox(name)
	case provider.AutoRules:
		return texts.KoeAgentAutoModeRules(name)
	}
	return texts.KoeAgentNotEligible(name)
}

// KoeAgentOption is an agent of the catalogue that fits Koe, with whether
// it can run it here now.
type KoeAgentOption struct {
	Info  provider.AgentInfo
	State KoeAgentState
}

// koeAgentState is info's state for Koe on this engine.
func (m *Manager) koeAgentState(info provider.AgentInfo) KoeAgentState {
	_, runs := m.providers[info.Kind]
	switch {
	case !KoeFits(info):
		return KoeAgentNotEligible
	case !info.Available || !runs:
		return KoeAgentNotInstalled
	case info.Login == provider.AgentLoginRequired:
		return KoeAgentSignedOut
	}
	return KoeAgentAvailable
}

// KoeAgents are the agents of the catalogue that fit Koe (KoeFits), in the
// catalogue's order, each with its state here; nil without a catalogue.
func (m *Manager) KoeAgents(ctx context.Context) []KoeAgentOption {
	if m.cfg.Agents == nil {
		return nil
	}
	var out []KoeAgentOption
	for _, info := range m.cfg.Agents.List(ctx) {
		if st := m.koeAgentState(info); st != KoeAgentNotEligible {
			out = append(out, KoeAgentOption{Info: info, State: st})
		}
	}
	return out
}

// KoeAgentError is an agent that cannot run Koe: the saved one when it is
// not available (ID set), or none at all (ID ""). It is ErrNoProvider.
type KoeAgentError struct {
	// ID and Name are the agent's; both "" when no agent can run Koe.
	ID, Name string
	State    KoeAgentState
	// AutoKind is the agent's kind of auto mode: why one that is not
	// eligible cannot run Koe.
	AutoKind provider.AutoKind
}

// DisplayName is the agent's name for the user: its product name, else
// its id.
func (e *KoeAgentError) DisplayName() string {
	if e.Name != "" {
		return e.Name
	}
	return e.ID
}

func (e *KoeAgentError) Error() string {
	if e.ID == "" {
		return "session: no agent can run Koe here: it needs an installed, signed-in agent with KoeCode's MCP tools, resume and an auto mode that judges each action"
	}
	return "session: " + strings.TrimSuffix(e.Text().Text, ".")
}

// Text is the localized reason why the agent cannot run Koe (the KoeWire
// refusal's detail); Error is its English.
func (e *KoeAgentError) Text() koewire.Text {
	name := e.DisplayName()
	switch e.State {
	case KoeAgentUnknown:
		return texts.KoeAgentUnknown(name)
	case KoeAgentNotInstalled:
		return texts.KoeAgentNotInstalled(name)
	case KoeAgentSignedOut:
		return texts.KoeAgentSignedOut(name)
	}
	return notEligibleText(name, e.AutoKind)
}

// Unwrap is ErrNoProvider: Koe has no agent to start on.
func (e *KoeAgentError) Unwrap() error { return ErrNoProvider }

// koeAgentError is the refusal of info for Koe, nil when it is available.
func (m *Manager) koeAgentError(id string, info provider.AgentInfo, known bool) error {
	st := KoeAgentNotInstalled
	if known {
		st = m.koeAgentState(info)
	}
	if st == KoeAgentAvailable {
		return nil
	}
	return &KoeAgentError{ID: id, Name: info.Name, State: st, AutoKind: info.AutoKind}
}

// SavedKoeAgent is the catalogue id of Koe's agent the setting keeps; ""
// when none is kept.
func (m *Manager) SavedKoeAgent() string {
	if m.cfg.KoeAgentSetting == nil {
		return ""
	}
	return m.cfg.KoeAgentSetting.KoeAgent()
}

// newKoeAgent is the catalogue id of a new Koe's agent: the saved one,
// which must be available (no fallback); else Claude Code when available;
// else the agent of a new session (Config.DefaultAgent) when it can run
// Koe; else the first available. The choice is saved. "" without a catalogue:
// the provider is chosen without the setting.
func (m *Manager) newKoeAgent(ctx context.Context) (string, error) {
	if m.cfg.Agents == nil {
		return "", nil
	}
	if saved := m.SavedKoeAgent(); saved != "" {
		info, ok := provider.LookupAgent(ctx, m.cfg.Agents, saved)
		return saved, m.koeAgentError(saved, info, ok)
	}
	id := m.chooseKoeAgent(ctx)
	if id == "" {
		return "", &KoeAgentError{}
	}
	if m.cfg.KoeAgentSetting != nil {
		if err := m.cfg.KoeAgentSetting.SetKoeAgent(id); err != nil {
			return "", err
		}
	}
	return id, nil
}

// chooseKoeAgent is the agent newKoeAgent gives a new Koe when none is
// saved, without saving it: Claude Code when available, else the agent of
// a new session when it can run Koe, else the first available; "" when
// none is.
func (m *Manager) chooseKoeAgent(ctx context.Context) string {
	var available []string
	for _, o := range m.KoeAgents(ctx) {
		if o.State == KoeAgentAvailable {
			available = append(available, o.Info.ID)
		}
	}
	if len(available) == 0 {
		return ""
	}
	switch {
	case slices.Contains(available, string(koewire.AgentProviderClaudeCode)):
		return string(koewire.AgentProviderClaudeCode)
	case m.cfg.DefaultAgent != nil && slices.Contains(available, m.cfg.DefaultAgent(ctx)):
		return m.cfg.DefaultAgent(ctx)
	}
	return available[0]
}

// SettleKoeAgent saves the agent an existing Koe runs on as Koe's agent
// when the setting says another or none: a Koe from before the setting
// keeps its agent and its conversation, and a change of agent cut short
// before its setting was saved is completed (Koe's record is its truth:
// switchKoeAgent writes it first). It does nothing without a Koe or a
// setting.
func (m *Manager) SettleKoeAgent() error {
	if m.cfg.KoeAgentSetting == nil {
		return nil
	}
	koe, ok := m.Orchestrator()
	if !ok {
		return nil
	}
	if id := m.agentID(Record{Session: koe}); id != m.SavedKoeAgent() {
		return m.cfg.KoeAgentSetting.SetKoeAgent(id)
	}
	return nil
}

// ErrKoeAgentNoSetting: this engine keeps no Koe's agent (no catalogue or
// no setting), so it cannot be changed.
var ErrKoeAgentNoSetting = errors.New("session: this engine keeps no Koe's agent")

// KoeBusyError refuses a change of Koe's agent while Koe is in the middle
// of something: a turn, or waiting for the user.
type KoeBusyError struct {
	// Reason is what Koe is doing, in English, for the logs.
	Reason string
}

func (e *KoeBusyError) Error() string {
	return "session: Koe's agent cannot change while Koe is " + e.Reason
}

// koeBusyReason is what Koe is in the middle of, "" while it is stopped or
// idle: the only times its agent may change.
func koeBusyReason(s koewire.Session) string {
	switch s.Status {
	case koewire.SessionStatusStopped:
		return ""
	case koewire.SessionStatusStarting:
		return "starting"
	}
	return BusyReason(s)
}

// CurrentKoeAgent is the catalogue id of Koe's agent: the saved one, else
// the agent an existing Koe runs on; "" when there is neither.
func (m *Manager) CurrentKoeAgent() string {
	if saved := m.SavedKoeAgent(); saved != "" {
		return saved
	}
	if koe, ok := m.Orchestrator(); ok {
		return m.agentID(Record{Session: koe})
	}
	return ""
}

// KoeAgentStateOf is the state for Koe of the agent with catalogue id id:
// KoeAgentUnknown when the catalogue has none.
func (m *Manager) KoeAgentStateOf(ctx context.Context, id string) KoeAgentState {
	if m.cfg.Agents == nil {
		return KoeAgentUnknown
	}
	info, ok := provider.LookupAgent(ctx, m.cfg.Agents, id)
	if !ok {
		return KoeAgentUnknown
	}
	return m.koeAgentState(info)
}

// KoeAgentChange is one change of Koe's agent: from the agent (catalogue
// id) and the conversation Koe had, to the new agent, at a time.
type KoeAgentChange struct {
	From string `json:"from"`
	// FromConversation is the agent's id of the conversation Koe had; ""
	// when it had none.
	FromConversation string    `json:"from_conversation,omitempty"`
	To               string    `json:"to"`
	At               time.Time `json:"at"`
}

// KoeAgentLog writes the changes of Koe's agent in Koe's log (the autonomy
// log). The KoeAgentSetting may implement it.
type KoeAgentLog interface {
	LogKoeAgentChange(KoeAgentChange)
}

// ChangeKoeAgent makes id, an agent of the catalogue, Koe's agent, and
// reports whether it changed. The agent Koe already has is no change, and
// nothing else is checked. Otherwise the agent must be available for Koe
// (a *KoeAgentError says why not) and Koe stopped or idle (*KoeBusyError).
// A refusal changes nothing.
//
// With a Koe, the same session moves to the new agent (switchKoeAgent):
// a new conversation, whose first message is the handoff; a Koe that was
// running starts again on it. Without one, only the setting is saved.
func (m *Manager) ChangeKoeAgent(ctx context.Context, id string) (bool, error) {
	if m.cfg.Agents == nil || m.cfg.KoeAgentSetting == nil {
		return false, ErrKoeAgentNoSetting
	}
	if id == m.CurrentKoeAgent() {
		return false, nil
	}
	info, ok := provider.LookupAgent(ctx, m.cfg.Agents, id)
	if !ok {
		return false, &KoeAgentError{ID: id, State: KoeAgentUnknown}
	}
	if err := m.koeAgentError(id, info, true); err != nil {
		return false, err
	}
	koe, ok := m.Orchestrator()
	if !ok {
		return true, m.cfg.KoeAgentSetting.SetKoeAgent(id)
	}
	if reason := koeBusyReason(koe); reason != "" {
		return false, &KoeBusyError{Reason: reason}
	}
	if err := m.switchKoeAgent(ctx, koe.ID, id, info); err != nil {
		return false, err
	}
	return true, nil
}

// switchKoeAgent moves Koe (id koeID), stopped or idle, to the agent to:
// a running Koe stops; one registry write gives its record the new
// provider and agent, clears its conversation and its model, and marks the
// handoff pending (Record.KoeHandoff); the setting follows, the change goes
// to Koe's log, clients get session.upsert, and a Koe that was running
// starts again on the new agent. Its id, name, folder and role stay, and
// so does everything kept by the session's id: subscriptions, inbox items,
// plans it owns, messages waiting for it. The old conversation stays in
// its agent's storage.
func (m *Manager) switchKoeAgent(ctx context.Context, koeID, to string, info provider.AgentInfo) error {
	koeID = ids.Norm(koeID)
	m.mu.Lock()
	l := m.live[koeID]
	m.mu.Unlock()
	running := l != nil
	if running {
		if err := stopWithin(ctx, l); err != nil {
			return err
		}
	}
	p, ok := m.providers[info.Kind]
	if !ok {
		return &KoeAgentError{ID: to, Name: info.Name, State: KoeAgentNotInstalled}
	}
	// The end of the conversation Koe had, for the handoff, read while Koe
	// is stopped and still on its agent; none when an earlier change's
	// handoff is still to come with no conversation since (it keeps its own).
	var excerpt *KoeExcerpt
	if rec, ok := m.store.Session(koeID); ok && (rec.KoeHandoff == nil || rec.AgentSessionID != "") {
		excerpt = m.koeExcerptOf(ctx, rec)
	}
	var change KoeAgentChange
	// No start may enter Koe while its record changes: start takes the live
	// table's lock to enter a session (as Delete).
	m.mu.Lock()
	if m.live[koeID] != nil {
		m.mu.Unlock()
		return &KoeBusyError{Reason: "starting"}
	}
	_, err := m.store.UpdateSession(koeID, func(r *Record) bool {
		change = KoeAgentChange{From: m.agentID(*r), FromConversation: r.AgentSessionID, To: to, At: m.cfg.Now().UTC()}
		handoff := change
		if r.KoeHandoff != nil && r.AgentSessionID == "" {
			// An earlier change whose conversation never began: the handoff
			// still comes from the conversation before it.
			handoff.From, handoff.FromConversation = r.KoeHandoff.From, r.KoeHandoff.FromConversation
		} else {
			if excerpt == nil {
				// Koe's record changed since it was read: no excerpt.
				excerpt = &KoeExcerpt{Unreadable: true}
			}
			r.KoeHandoffExcerpt = excerpt
		}
		kind := info.Kind
		r.Session.Provider = &kind
		r.Session.Agent = nil
		if kind == koewire.AgentProviderAcp {
			r.Session.Agent = new(to)
		}
		r.Session.ProviderCapabilities = slices.Clone(p.Capabilities())
		r.AgentSessionID = ""
		r.Model = "" // the old agent's model means nothing to the new one
		r.KoeHandoff = &handoff
		return true
	})
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.cfg.Log.Info("Koe's agent changed", "from", change.From, "from_conversation", change.FromConversation, "to", to)
	if err := m.cfg.KoeAgentSetting.SetKoeAgent(to); err != nil {
		// The record is Koe's truth: the next start saves it (SettleKoeAgent).
		m.cfg.Log.Warn("Koe's agent setting not saved", "agent", to, "err", err)
	}
	if lg, ok := m.cfg.KoeAgentSetting.(KoeAgentLog); ok {
		lg.LogKoeAgentChange(change)
	}
	if rec, ok := m.store.Session(koeID); ok {
		m.upsertSession(recordSession(rec, m.planNeedsOf(rec.ID())))
	}
	if running {
		if err := m.Resume(ctx, koeID); err != nil {
			m.cfg.Log.Warn("Koe did not start on its new agent", "agent", to, "err", err)
		}
	}
	return nil
}

// KoeHandoffPending is the change of Koe's agent whose handoff is still to
// come, when Koe (id) has one.
func (m *Manager) KoeHandoffPending(id string) (KoeAgentChange, bool) {
	rec, ok := m.store.Session(ids.Norm(id))
	if !ok || !rec.Session.IsOrchestrator || rec.KoeHandoff == nil {
		return KoeAgentChange{}, false
	}
	return *rec.KoeHandoff, true
}

// koeHandoffDone clears Koe's pending handoff once it has been delivered.
func (m *Manager) koeHandoffDone(id string) error {
	_, err := m.store.UpdateSession(ids.Norm(id), func(r *Record) bool {
		if r.KoeHandoff == nil {
			return false
		}
		r.KoeHandoff, r.KoeHandoffExcerpt = nil, nil
		return true
	})
	return err
}

// koeStartError is why Koe (rec) cannot start on its agent: the saved one
// is no longer available (a *KoeAgentError naming it and why). The engine
// never moves Koe to another agent by itself. nil for any other session,
// or without a catalogue or a setting.
func (m *Manager) koeStartError(ctx context.Context, rec Record) error {
	if !rec.Session.IsOrchestrator || m.cfg.Agents == nil || m.cfg.KoeAgentSetting == nil {
		return nil
	}
	id := m.agentID(rec)
	info, ok := provider.LookupAgent(ctx, m.cfg.Agents, id)
	return m.koeAgentError(id, info, ok)
}
