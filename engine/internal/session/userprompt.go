// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Prompt is a prompt for a session.
type Prompt struct {
	Images []koewire.PromptImage
	Text   string
	// Origin is where it came from (provenance.Device, Digest, Plan).
	Origin provenance.Origin
	// Voice: it was spoken; Language is the user's language for the voice
	// context (VoiceOptions.language; English when empty).
	Voice    bool
	Language string
	// MessageID is the client's id of the message, and of its chat item:
	// received now, delivered when the agent accepts it.
	MessageID string
	// DeviceName is the device the prompt came from, for its chat item.
	DeviceName string
	// Lifetime, when not zero, is how long its provenance waits for the
	// agent to accept it; the registry's when
	// zero.
	Lifetime time.Duration
	// Hold, when not nil, also ends the wait of the turn gate (the caller's
	// connection, for a client's session.send): a prompt held by a drain
	// is dropped unanswered once its client is gone.
	Hold context.Context
}

// SendPrompt records the prompt's provenance and types it into the agent.
// It returns once the prompt was written whole. It goes through the turn
// gate (Config.Gate): while the engine drains before an exit it waits,
// and nothing is typed.
func (m *Manager) SendPrompt(ctx context.Context, id string, p Prompt) error {
	release, err := m.enterGate(ctx, p.Hold)
	if err != nil {
		return err
	}
	// Released once typed: the turn is then busy (UserPromptSubmitted).
	defer release()
	return m.sendPromptTo(ctx, id, p)
}

// enterGate enters the turn gate, waiting until ctx or hold ends.
func (m *Manager) enterGate(ctx, hold context.Context) (release func(), err error) {
	if hold != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(hold, cancel)
		defer stop()
	}
	return m.cfg.Gate.Enter(ctx)
}

// sendPromptTo is SendPrompt once through the gate.
func (m *Manager) sendPromptTo(ctx context.Context, id string, p Prompt) error {
	id = ids.Norm(id)
	l, err := m.running(ctx, id)
	if err != nil {
		return err
	}
	err = m.sendPrompt(ctx, l, p, sendOptions{})
	if errors.Is(err, provider.ErrNoTurn) {
		// A cancel stopped the prompt before its Enter: the user asked for
		// it, so the send did what it was told.
		return nil
	}
	return err
}

// sendOptions are what DeliverMessage adds to a prompt: the id of its peer item
// and the provider's NewTurn.
type sendOptions struct {
	messageID string
	newTurn   bool
}

// sendPrompt is SendPrompt into the running session l.
func (m *Manager) sendPrompt(ctx context.Context, l *liveSession, p Prompt, o sendOptions) error {
	id := l.id
	if strings.TrimSpace(p.Text) == "" && len(p.Images) == 0 {
		return errors.New("session: empty prompt")
	}
	// The engine's own prompts (a digest, a send of Koe, a plan's notice,
	// another session's message) show as a peer item, not a user one: its
	// id is chosen here, before typing, so the live item and the
	// history's copy of its transcript line agree from the start.
	messageID := p.MessageID
	if messageID == "" && provenance.FromApp(p.Origin) {
		messageID = o.messageID
		if messageID == "" {
			messageID = ids.UUID()
		}
	}
	out := provider.Prompt{Text: p.Text, Voice: p.Voice, MessageID: messageID, NewTurn: o.newTurn}
	refs, err := m.prepareImages(id, l.ps, p, &out)
	if err != nil {
		return err
	}
	if out.BindImages != nil {
		// A provider can refuse before it has a transcript key, e.g. busy.
		defer func() {
			if out.BindImages != nil {
				m.removeImageBytes(id, refs)
			}
		}()
	}
	entry := m.prov.Record(id, out.Text, provenance.Entry{Origin: p.Origin, Voice: p.Voice, Language: p.Language, MessageID: messageID, Lifetime: p.Lifetime,
		// While the agent waits for the user its provider may hold the
		// prompt, for as long as the user takes to answer.
		Kept: p.Lifetime == 0 && m.CanTakeInput(id).Has(holdsForUser)})
	var items []koewire.ChatItem
	if p.MessageID != "" {
		it := chatItem(id, p.MessageID, koewire.ChatItemKindUser, time.Time{})
		it.User = &koewire.ChatUser{Images: refs, Text: p.Text, Voice: p.Voice, Delivery: koewire.ChatUserDeliveryReceived, DeviceName: koewire.OptString(p.DeviceName)}
		items = append(items, it)
	}
	// The app or another session writing, not the user: their turn is a
	// background one (the agent's prompt hook says so too, from their
	// tags).
	origin := koewire.TurnOriginUser
	if provenance.FromApp(p.Origin) {
		origin = koewire.TurnOriginBackground
	}
	before, _ := l.turnState()
	// Typing opens the turn before the agent's own hook says so: a turn
	// the agent never takes has only this line in engine.log.
	m.cfg.Log.Info("prompt typed", "session", id, "origin", string(p.Origin.Kind), "state", string(before), "message_id", messageID)
	// Keep the app's local, retryable copy until the keyboard accepts the
	// prompt. A received row would supersede it even on ErrInputInUse.
	var show func()
	if len(items) != 0 && l.ps.Launch().Terminal == provider.TerminalAlways {
		row := items[0]
		show = sync.OnceFunc(func() { m.publishChat(row) })
		l.pendingRows.Store(messageID, show)
		defer l.pendingRows.Delete(messageID)
		items = nil
	}
	l.apply(PromptTyped(origin, messageID, out.Text, p.Origin), nil, items...)
	l.discardLeftInBox()
	out.ID = entry.ID
	if provenance.FromClient(p.Origin) {
		out.BindDraft = func(separator string) {
			m.prov.BindDraft(id, entry.ID, separator)
			m.typedMu.Lock()
			for _, line := range m.typed[id] {
				line.submitted = entry.ID
			}
			m.typedMu.Unlock()
		}
	}
	if err := l.ps.SendPrompt(ctx, out); err != nil {
		if show != nil && !errors.Is(err, provider.ErrInputInUse) {
			show()
		}
		// Not typed: nothing may match its record later, and the turn it
		// opened never began (else it would stay processing until a
		// cancel). It ends with no «turn finished»; a turn that already
		// ran, or that the agent took, goes on.
		m.prov.Drop(entry)
		m.resolveDraft(id, entry.ID, false)
		var unsupported *provider.CommandUnsupportedError
		if errors.As(err, &unsupported) {
			m.commandUnsupported(l, p, messageID, unsupported.Command)
			return nil
		}
		m.cfg.Log.Info("prompt not typed", "session", id, "err", err)
		var notSent []koewire.ChatItem
		if errors.Is(err, provider.ErrNoTurn) && p.MessageID != "" {
			// A cancel stopped it before its Enter: it never reached the
			// agent, so the user's item shows it discarded.
			it := chatItem(id, p.MessageID, koewire.ChatItemKindUser, time.Time{})
			it.User = &koewire.ChatUser{Images: refs, Text: p.Text, Voice: p.Voice, Delivery: koewire.ChatUserDeliveryDiscarded, DeviceName: koewire.OptString(p.DeviceName)}
			notSent = append(notSent, it)
		}
		// The provider refused the typing (a busy agent, the user typing
		// in its input box): no turn ran, and the prompt waits to be sent
		// again (DeliverMessage).
		refused := errors.Is(err, provider.ErrBusy) || errors.Is(err, provider.ErrInputInUse)
		in := PromptNotSent(messageID, out.Text)
		if refused {
			// No turn's end is raised for it.
			in = PromptRefused(messageID, out.Text)
		}
		_, in.Left = errors.AsType[*provider.PromptLeftError](err)
		l.apply(in, nil, notSent...)
		if !refused && !errors.Is(err, provider.ErrNoTurn) {
			// A refused typing is no error: DeliverMessage tries again
			// later. Nor is a cancel that stopped the prompt before it was
			// sent (ErrNoTurn): the user asked for it.
			m.publishError(id, err)
		}
		return err
	}
	if show != nil {
		show()
	}
	return nil
}

// Cancel interrupts the session's turn. The session then waits, in
// cancelling, for the agent's own signal that the turn ended: no clock ends
// it. With no turn shown nothing is sent. When the agent runs none
// (provider.ErrNoTurn: nothing was sent to it) the turn the session shows
// ends at once. A cancel that only stopped a prompt being typed
// (provider.ErrPromptStopped) ends that prompt alone, as not sent; when the
// agent runs a turn it confirmed (the prompt was sent while it worked)
// that turn still gets the interrupt, and otherwise the turn the session
// shows ends as with provider.ErrNoTurn. When writing the interrupt fails, the turn is unchanged and
// the error is returned. The main thread's open requests close, denied,
// with the interrupt. A background subagent's request stays open, as the
// agent keeps it: the interrupt stops the main turn, not the subagent.
// With no turn open (only background subagents asked, after the main turn
// ended) each one is refused through the answer path instead. Every cancel
// is logged with the state it found.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	id = ids.Norm(id)
	l, err := m.running(ctx, id)
	if err != nil {
		return err
	}
	state, turn := l.turnState()
	if !state.IsBusy() && state != StateAwaitingPermission {
		// The turn already ended (its Stop came first): an interrupt would
		// reach an idle agent.
		m.cfg.Log.Info("session.cancel", "session", id, "state", string(state), "interrupt_sent", false)
		return nil
	}
	if state == StateAwaitingPermission && !turn.Open {
		// Only subagents' requests are open, after the main turn ended (a
		// main-thread one always has its turn): the cancel refuses each one
		// through the answer path, oldest first. An interrupt would wait in
		// cancelling for an end no main turn will send.
		m.cfg.Log.Info("session.cancel", "session", id, "state", string(state), "interrupt_sent", false, "subagent_permission_denied", true)
		for _, p := range l.openRequests() {
			if err := m.AnswerPermission(ctx, id, p.RequestID, provider.PermissionAnswer{}); err != nil && !errors.Is(err, ErrNoPendingQuery) {
				return err
			}
		}
		return nil
	}
	// The agent's ask_user calls wait on the engine, and an agent inside
	// one may take the interrupt only once it returns: they end
	// unanswered first, through the queue. So do the calls that wait for
	// the user's yes, and a yes no call used yet goes with the turn.
	l.refuseEngineRequests()
	l.forgetConsents()
	err = l.ps.Cancel(ctx)
	for errors.Is(err, provider.ErrPromptStopped) && l.agentRunsTurn() {
		// The cancel stopped a prompt before its Enter, typed into a turn
		// the agent runs: that prompt ends as not sent (sendPrompt), and
		// the running turn is interrupted now. Each pass stops another
		// prompt being typed, or types the interrupt.
		err = l.ps.Cancel(ctx)
	}
	sent := err == nil
	noTurn := errors.Is(err, provider.ErrNoTurn) || errors.Is(err, provider.ErrPromptStopped)
	if noTurn {
		err = nil
	}
	m.cfg.Log.Info("session.cancel", "session", id, "state", string(state), "turn_origin", string(turn.Origin), "interrupt_sent", sent, "err", err)
	if err != nil {
		return err
	}
	if noTurn {
		l.apply(NoTurnInAgent(), nil)
		return nil
	}
	// The chat says the turn was interrupted; the agent ends it.
	l.apply(UserCancelled(), nil, l.status(koewire.ChatStatusCodeCancelled, "", m.cfg.Now()))
	return nil
}

// commandUnsupported ends a prompt that is a slash command the agent does
// not support (provider.CommandUnsupportedError): nothing was sent, so the
// turn it opened ends with no «turn finished», the prompt shows as
// discarded and a status line says the agent does not support it.
func (m *Manager) commandUnsupported(l *liveSession, p Prompt, messageID, command string) {
	m.cfg.Log.Info("slash command not supported", "session", l.id, "command", command)
	ctx := context.Background()
	rec, _ := m.store.Session(l.id)
	line := l.status(koewire.ChatStatusCodeCommandUnsupported, "", m.cfg.Now())
	msg := texts.ChatCommandUnsupported(provider.AgentName(ctx, m.cfg.Agents, m.agentID(rec)), command)
	line.Status.Message = &msg
	line.Status.Text = koewire.OptString(msg.Text)
	items := []koewire.ChatItem{line}
	if p.MessageID != "" {
		it := chatItem(l.id, p.MessageID, koewire.ChatItemKindUser, time.Time{})
		it.User = &koewire.ChatUser{Text: p.Text, Voice: p.Voice, Delivery: koewire.ChatUserDeliveryDiscarded, DeviceName: koewire.OptString(p.DeviceName)}
		items = append([]koewire.ChatItem{it}, items...)
	}
	l.apply(PromptNotSent(messageID, p.Text), nil, items...)
}
