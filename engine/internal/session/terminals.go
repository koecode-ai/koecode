// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// DefaultUnwatchedGrace is Config.UnwatchedGrace's default.
const DefaultUnwatchedGrace = 2 * time.Second

// Terminal is the running session's live terminal in slot (agent or
// shell): ErrNotRunning when there is none, ErrTerminalUnavailable for
// the agent slot of a session without one (provider.TerminalNever). The
// agent terminal of a session that needs it on demand
// (provider.TerminalOnDemand) is started here, for the viewer about to
// subscribe, and stops once nobody has watched it for
// Config.UnwatchedGrace (the session and the rest of its processes go on).
// While the provider says it cannot start yet (provider.Launch.Waiting),
// the viewer gets a terminal with no process that shows the waiting text;
// its process starts in it once the launch is ready (launchChanged, or the
// next Terminal), so the viewer does not subscribe again.
func (m *Manager) Terminal(id string, slot term.Slot) (*term.Terminal, error) {
	id = ids.Norm(id)
	l, err := m.running(context.Background(), id)
	if err != nil {
		return nil, err
	}
	owner := host.SessionOwner(id)
	var launch provider.Launch
	if slot == term.SlotAgent {
		launch = l.ps.Launch()
	}
	if launch.Terminal == provider.TerminalNever {
		// Nothing is started nor opened for it (no process, no socket).
		return nil, m.chatOnly(id)
	}
	if launch.Terminal != provider.TerminalOnDemand {
		if t := m.procs.Get(owner, string(slot)); t != nil {
			return t, nil
		}
		return nil, ErrNotRunning
	}
	defer m.onDemand.Lock(id)()
	// Read again under the lock: a /clear (endOnDemandTerminal) may have
	// moved the session to another conversation since.
	launch = l.ps.Launch()
	if t := m.procs.Get(owner, string(slot)); t != nil {
		if t.Waiting() {
			// Its launch may be ready now: a viewer that subscribes within
			// the grace of an unwatched one is served here.
			if err := m.startWaiting(id, l, t, launch); err != nil {
				return nil, err
			}
		}
		return t, nil
	}
	var placed atomic.Pointer[term.Terminal]
	unwatched := func() {
		if t := placed.Load(); t != nil {
			m.stopUnwatched(id, owner, t)
		}
	}
	var t *term.Terminal
	switch {
	case launch.Command.Path != "":
		spec := m.agentSpec(launch, l.cwd)
		spec.Unwatched = unwatched
		started, err := m.procs.Start(owner, string(term.SlotAgent), spec)
		if err != nil {
			return nil, err
		}
		l.ps.Attach(started)
		t = started
	case launch.Waiting != "":
		w := term.Waiting{Text: waitingLine(launch.Waiting), Cols: m.cfg.Cols, Rows: m.cfg.Rows, Unwatched: unwatched}
		waiting, err := m.procs.Place(owner, string(term.SlotAgent), w)
		if err != nil {
			return nil, err
		}
		l.agentWait, l.waitConv = waiting, l.ps.AgentSessionID()
		t = waiting
	default:
		return nil, ErrTerminalUnavailable
	}
	placed.Store(t)
	// A viewer that never subscribes (its call failed) leaves it unwatched
	// from the start.
	m.stopUnwatched(id, owner, t)
	return t, nil
}

// waitingLine is the waiting text of a provider.Launch as a terminal
// shows it: its lines end in CR LF, and so does the last one.
func waitingLine(text string) []byte {
	text = strings.ReplaceAll(strings.TrimRight(text, "\r\n"), "\r\n", "\n")
	return []byte(strings.ReplaceAll(text, "\n", "\r\n") + "\r\n")
}

// startWaiting starts launch's command in t, the waiting agent terminal of
// session id, and hands it to the provider (Attach), when the launch has a
// command and t still waits for the conversation the session follows now;
// otherwise it does nothing (a /clear ends t: endOnDemandTerminal). The
// onDemand lock is held.
func (m *Manager) startWaiting(id string, l *liveSession, t *term.Terminal, launch provider.Launch) error {
	if launch.Command.Path == "" || l.agentWait != t || l.waitConv != l.ps.AgentSessionID() {
		return nil
	}
	// The terminal keeps its size and its Unwatched wiring.
	spec := m.agentSpec(launch, l.cwd)
	if _, err := m.procs.StartWaiting(host.SessionOwner(id), string(term.SlotAgent), spec); err != nil {
		return err
	}
	l.agentWait, l.waitConv = nil, ""
	l.ps.Attach(t)
	return nil
}

// launchChanged acts on the provider's EvLaunchChanged for conversation
// conv of session id: the waiting agent terminal gets its process when
// somebody watches it, it still waits for conv and the session still
// follows conv, and the launch has a command now. Otherwise nothing starts:
// nobody would see it, or it would show a conversation the session left.
// It runs off the event goroutine, as starting may wait for the lock.
func (m *Manager) launchChanged(id string, l *liveSession, conv string) {
	go func() {
		defer func() {
			if fn := m.launchHandled.Load(); fn != nil {
				(*fn)(id)
			}
		}()
		defer m.onDemand.Lock(id)()
		t := m.procs.Get(host.SessionOwner(id), string(term.SlotAgent))
		if t == nil || !t.Waiting() || t.Viewers() == 0 || conv == "" || l.waitConv != conv {
			return
		}
		launch := l.ps.Launch()
		if launch.Terminal != provider.TerminalOnDemand {
			return
		}
		if err := m.startWaiting(id, l, t, launch); err != nil {
			m.reportError(id, fmt.Errorf("starting the agent terminal: %w", err))
		}
	}()
}

// endOnDemandTerminal ends the on-demand agent terminal of session id
// once its agent moved to another conversation (/clear): the TUI showed
// the old one, where its turns would run unseen. The next viewer starts
// one on the new conversation. A terminal that always runs (Claude Code's)
// follows the agent itself and is left alone, and so is one that made the
// move itself (provider.Event.FromTerminal): it already shows the new
// conversation (live.go).
func (m *Manager) endOnDemandTerminal(id string, l *liveSession) {
	if l.ps.Launch().Terminal != provider.TerminalOnDemand {
		return
	}
	owner := host.SessionOwner(id)
	go func() {
		defer m.onDemand.Lock(id)()
		if m.procs.Get(owner, string(term.SlotAgent)) != nil {
			m.procs.Release(owner, string(term.SlotAgent))
		}
	}()
}

// RunningTerminal is the running session's terminal in slot when its
// process runs now, else ErrNotRunning (ErrTerminalUnavailable for the
// agent slot of a provider.TerminalNever session). Unlike Terminal it
// never starts an on-demand agent terminal: what is typed with nobody
// watching does not start a TUI that would not be ready for it, and a
// terminal waiting for its process (provider.Launch.Waiting) is not
// running: nothing would take what is typed.
func (m *Manager) RunningTerminal(id string, slot term.Slot) (*term.Terminal, error) {
	id = ids.Norm(id)
	l, err := m.running(context.Background(), id)
	if err != nil {
		return nil, err
	}
	if slot == term.SlotAgent && l.ps.Launch().Terminal == provider.TerminalNever {
		return nil, m.chatOnly(id)
	}
	if t := m.procs.Get(host.SessionOwner(id), string(slot)); t != nil && !t.Waiting() {
		return t, nil
	}
	return nil, ErrNotRunning
}

// stopUnwatched stops the on-demand agent terminal t of owner once
// Config.UnwatchedGrace has passed, if nobody watches it then and it is
// still the slot's.
func (m *Manager) stopUnwatched(id string, owner host.Owner, t *term.Terminal) {
	time.AfterFunc(m.cfg.UnwatchedGrace, func() {
		defer m.onDemand.Lock(id)()
		if t.Viewers() > 0 || m.procs.Get(owner, string(term.SlotAgent)) != t {
			return
		}
		if err := m.procs.Close(owner, string(term.SlotAgent)); err != nil {
			m.reportError(id, fmt.Errorf("stopping the unwatched agent terminal: %w", err))
		}
	})
}

// TerminalInput takes note of what a client (origin) typed into a session's
// terminal in slot, before the client's input reaches it, and ends the wait
// of a held peer message: each line
// submitted in the agent terminal is recorded as typed by origin
// (provenance), so the agent's acceptance of that prompt knows where it
// came from. The caller writes data to the terminal itself (it may hold the
// driver role). Unknown sessions are ignored.
func (m *Manager) TerminalInput(id string, slot term.Slot, origin provenance.Origin, data []byte) {
	id = ids.Norm(id)
	if slot != term.SlotAgent || len(data) == 0 {
		return
	}
	m.typedMu.Lock()
	byOrigin := m.typed[id]
	if byOrigin == nil {
		if _, ok := m.store.Session(id); !ok {
			m.typedMu.Unlock()
			return
		}
		byOrigin = map[provenance.Origin]*typedLine{}
		m.typed[id] = byOrigin
	}
	tl := byOrigin[origin]
	if tl == nil {
		tl = &typedLine{}
		byOrigin[origin] = tl
	}
	wasCleared := tl.keys.DoubleEscape()
	keys := tl.keys.LineKeys(data)
	typed := len(keys) != 0 || tl.keys.DoubleEscape()
	if !typed && !wasCleared {
		m.typedMu.Unlock()
		return
	}
	if typed && tl.submitted != "" {
		// Keys held during a paste land after Enter, even if the hook
		// acknowledging the previous draft has not arrived yet.
		tl.reset()
		tl.submitted = ""
	}
	lines := tl.feed(keys)
	_, wasTyping := m.typing[id]
	if typed {
		m.armTypingLocked(id)
	}
	m.updateUnsentLocked(id)
	m.typedMu.Unlock()
	if !typed {
		// The second Escape opened a report. Restore the draft without
		// counting the report itself as another key.
		m.inputChanged(id)
		return
	}
	if !wasTyping {
		// What a client sent that holds the engine's own input for
		// RecentTyping: its shape only, never its text.
		m.cfg.Log.Info("terminal input holds the session's input", "session", id, "origin", string(origin.Kind),
			"client", origin.DeviceID, "bytes", len(data), "shape", inputShape(data))
	}
	for _, line := range lines {
		m.prov.Record(id, line, provenance.Entry{Origin: origin})
	}
	// The user answers a held peer message in the terminal.
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l != nil {
		l.stopHolding()
		l.typedAnswer(data)
	}
	m.inputChanged(id)
}

func (m *Manager) updateUnsentLocked(id string) {
	for _, line := range m.typed[id] {
		if line.pending() {
			m.unsent[id] = true
			return
		}
	}
	delete(m.unsent, id)
}

// resolveDraft leaves later edits alone, including another device's.
func (m *Manager) resolveDraft(id, promptID string, accepted bool) {
	m.typedMu.Lock()
	defer m.typedMu.Unlock()
	for origin, line := range m.typed[id] {
		if line.submitted == promptID {
			if accepted {
				delete(m.typed[id], origin)
			} else {
				line.submitted = ""
			}
		}
	}
	m.updateUnsentLocked(id)
}

// forgetTyped drops the lines being typed into a session's terminals.
func (m *Manager) forgetTyped(id string) {
	m.typedMu.Lock()
	delete(m.typed, id)
	delete(m.unsent, id)
	if t := m.typing[id]; t != nil {
		t.Stop()
		delete(m.typing, id)
	}
	m.typedMu.Unlock()
}

// SetVoiceActive tells the manager how to know that a client is in a
// voice exchange with a session (server.Dispatcher.VoiceActive).
func (m *Manager) SetVoiceActive(fn func(id string) bool) {
	m.voiceActive.Store(&fn)
}

// Shell is the running session's shell slot, starting its login shell
// (`$SHELL -l -i`, in the session's cwd, at cols×rows) when it is not
// running: first use, or the user exited it.
func (m *Manager) Shell(id string, cols, rows uint16) (*term.Terminal, error) {
	id = ids.Norm(id)
	l, err := m.running(context.Background(), id)
	if err != nil {
		return nil, err
	}
	spec := term.LoginShell("", "")
	spec.Dir, spec.Env, spec.Cols, spec.Rows = l.cwd, m.cfg.ShellEnv, cols, rows
	return m.procs.Ensure(host.SessionOwner(id), string(term.SlotShell), spec)
}

// CloseTerminal ends the running session's terminal in slot, if any. The
// slot is free when it returns (a terminal asked for afterwards is a new
// one); the process group ends in the background, and closing the session
// waits for it.
func (m *Manager) CloseTerminal(id string, slot term.Slot) error {
	id = ids.Norm(id)
	if _, err := m.running(context.Background(), id); err != nil {
		return err
	}
	m.procs.Release(host.SessionOwner(id), string(slot))
	return nil
}

// ChatOnlyError is the agent terminal of a session whose agent has none
// (provider.TerminalNever): it is ErrTerminalUnavailable, with the text a
// person reads (texts.TerminalChatOnly).
type ChatOnlyError struct {
	Detail koewire.Text
}

func (e *ChatOnlyError) Error() string { return ErrTerminalUnavailable.Error() }

// Is makes it ErrTerminalUnavailable.
func (e *ChatOnlyError) Is(target error) bool { return target == ErrTerminalUnavailable }

// chatOnly is the ChatOnlyError of session id, naming its agent.
func (m *Manager) chatOnly(id string) error {
	name := ""
	if rec, ok := m.store.Session(id); ok {
		name = provider.AgentName(context.Background(), m.cfg.Agents, m.agentID(rec))
	}
	return &ChatOnlyError{Detail: texts.TerminalChatOnly(name)}
}
