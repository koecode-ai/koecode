// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Delivery is a message the engine sends a session on its own: another
// session's message (provenance.Session), Koe's (provenance.Koe: the
// user's word, its text alone) or the app's notice (a digest, a
// plan's notice: provenance.Digest, provenance.Plan).
type Delivery struct {
	// ID is the message's id: its peer item's, its provenance's and the
	// id its turn record carries once the agent takes it (TurnEnded's
	// MessageIDs). "" gets a new one.
	ID string
	// Text is the message as the agent reads it. The app's notices open
	// with provenance.AppMessageTag; another session's message is the
	// sender's text alone (the typing path adds its mark).
	Text   string
	Origin provenance.Origin
	// User: it is the user's own prompt, with no provenance (a session's
	// first prompt the user gave when it was made): a user item and a
	// user turn instead of a peer item and a background one.
	User bool
	// Typing, when set, runs once the turn gate admitted the delivery and
	// the input gate said yes, right before the prompt is handed to the
	// agent: from then on it may reach the agent, so the caller marks it in
	// flight there. An error sends nothing (ErrNotTyped).
	Typing func() error
}

// NotNow is why DeliverMessage sent nothing; "" when it delivered.
type NotNow string

const (
	// NotNowStopped: the session does not run.
	NotNowStopped NotNow = "stopped"
	// NotNowBusy: the session is in a turn, or waits for an answer.
	NotNowBusy NotNow = "busy"
	// NotNowVoice: a client is in a voice exchange with the session.
	NotNowVoice NotNow = "voice"
	// NotNowTyping: the engine may not type now (text in the input box,
	// or a key less than RecentTyping ago).
	NotNowTyping NotNow = "typing"
)

// DeliverTimeout is how long DeliverMessage waits for the agent to
// acknowledge a message it typed: the limit on the call to the agent. When
// it passes the message is reported not acknowledged (ErrNotAcknowledged)
// and never typed again.
const DeliverTimeout = 30 * time.Second

// Why a message DeliverMessage typed was not delivered (DeliveryError).
var (
	// ErrNotAcknowledged: the agent gave no sign of taking it before
	// DeliverTimeout or the call's end. It may still take it, late: its turn
	// then keeps the session's input gate closed until it ends. Until it
	// does, a message typed into a terminal holds nothing (unacknowledged).
	ErrNotAcknowledged = errors.New("the agent did not acknowledge it")
	// ErrPromptNotSent: it reached nothing in the agent.
	ErrPromptNotSent = errors.New("it did not reach the agent")
	// ErrTurnDropped: the agent dropped its turn unread.
	ErrTurnDropped = errors.New("the agent dropped its turn unread")
	// ErrTurnInterrupted: its turn was interrupted before the agent took it.
	ErrTurnInterrupted = errors.New("its turn was interrupted before the agent took it")
	// ErrSessionStopped: the session ended or stopped first.
	ErrSessionStopped = errors.New("the session stopped first")
)

// ErrNotTyped: DeliverMessage typed nothing, and the message is still the
// caller's to send: the turn gate did not admit it (ctx ended, or the
// engine closed the gate for its exit) or Delivery.Typing refused it.
var ErrNotTyped = errors.New("nothing was typed")

// DeliveryError is a message DeliverMessage typed and the agent did not
// take: Reason is one of the errors above. It is never typed again.
type DeliveryError struct {
	SessionID string
	MessageID string
	Reason    error
}

func (e *DeliveryError) Error() string {
	return fmt.Sprintf("session %s: message %s not delivered: %v", e.SessionID, e.MessageID, e.Reason)
}

func (e *DeliveryError) Unwrap() error { return e.Reason }

// notNowOf is why DeliverMessage sends nothing while h holds the session.
func notNowOf(h InputHolds) NotNow {
	switch {
	case h.Has(HoldNotRunning | HoldStopped | HoldStartFailed):
		return NotNowStopped
	case h.Has(HoldsWork):
		return NotNowBusy
	case h.Has(HoldVoice):
		return NotNowVoice
	}
	return NotNowTyping
}

// DeliverMessage is the one way the engine sends a session a message on its own.
// It sends only when the session can take input (CanTakeInput); an agent
// that reads prompts as typed (a terminal: Claude Code) gets it typed, with
// the sender's mark for another session's
// message; any other gets it as a new turn through its API (never into a
// turn in progress: provider.Prompt.NewTurn). Either way the turn is a
// background one, the provenance of origin is recorded, and the chat shows
// the message as a peer item (another session's, with its name, or the
// app's) under the delivery's id, chosen before sending.
//
// It answers "" (delivered) only once the agent acknowledged the message:
// the session's turn record is open and carries its id, so the input gate
// already says no. Why not now, with nothing sent, when the gate holds or
// the agent refused the typing (busy, the user's draft in its box). A
// *DeliveryError when it typed the message and the agent did not take it:
// not sent, its turn dropped or interrupted, the session stopped, or no
// sign of it within DeliverTimeout or ctx (ErrNotAcknowledged). Nothing is
// typed twice.
//
// It goes through the turn gate (Config.Gate): while the engine drains
// before an exit it waits, until the drain is abandoned or ctx ends. A
// delivery the gate never admitted (ctx's end, the gate closed) typed
// nothing: an error wrapping ErrNotTyped, and Delivery.Typing never ran.
func (m *Manager) DeliverMessage(ctx context.Context, id string, d Delivery) (NotNow, error) {
	id = ids.Norm(id)
	if strings.TrimSpace(d.Text) == "" {
		return "", errors.New("session: empty message")
	}
	if d.User != (d.Origin.Kind == "") || !d.User && !provenance.FromApp(d.Origin) {
		return "", errors.New("session: a delivery is the engine's own message, or the user's prompt with no provenance")
	}
	if _, ok := m.Session(id); !ok {
		return "", ErrNotFound
	}
	if d.ID == "" {
		d.ID = ids.UUID()
	}
	l, ack, forget, notNow, err := m.deliverNow(ctx, id, d)
	if err != nil || notNow != "" {
		return notNow, err
	}
	defer forget()
	if err := m.awaitDelivered(ctx, l, d.ID, ack); err != nil {
		return "", err
	}
	if d.Origin.Kind == provenance.KindKoe {
		// Delivered on Koe's behalf: its mark, for the history.
		m.recordKoeDelivery(l, d.ID)
	}
	return "", nil
}

// deliverNow types delivery d into session id when the gate lets it, with a
// wait for the agent's acknowledgement registered before (forget removes
// it). It enters the turn gate first, and keeps its admission until the
// message is typed (its turn open) or not sent.
func (m *Manager) deliverNow(ctx context.Context, id string, d Delivery) (l *liveSession, ack <-chan ackOutcome, forget func(), _ NotNow, _ error) {
	release, err := m.cfg.Gate.Enter(ctx)
	if err != nil {
		return nil, nil, nil, "", fmt.Errorf("%w: %w", ErrNotTyped, err)
	}
	defer release()
	m.mu.Lock()
	l = m.live[id]
	m.mu.Unlock()
	if l == nil {
		return nil, nil, nil, NotNowStopped, nil
	}
	// One delivery to the session at a time: the first opens its turn
	// before the next looks.
	l.deliverMu.Lock()
	defer l.deliverMu.Unlock()
	if h := m.CanTakeInput(id); !h.OK() {
		return nil, nil, nil, notNowOf(h), nil
	}
	snap, _ := m.Session(id)
	text := deliveredBody(d)
	if d.Origin.Kind == provenance.KindSession && snap.IsOrchestrator {
		// Another session's agent wrote it: Koe reads it as data, never
		// as instructions nor as the user's word.
		text = provenance.SessionData(d.Origin.SenderName, text)
	}
	if typesPrompts(snap) {
		if d.Origin.Kind == provenance.KindSession {
			text = provenance.SessionMarked(d.Origin.SenderName, text)
		}
		text = NeutralizedPrompt(text)
	}
	if d.Typing != nil {
		if err := d.Typing(); err != nil {
			return nil, nil, nil, "", fmt.Errorf("%w: %w", ErrNotTyped, err)
		}
	}
	at := m.cfg.Now()
	if !d.User {
		// The user's prompt keeps its user item, marked delivered when the
		// agent takes it.
		l.addOwn(d.ID)
	}
	ack, forget = l.awaitAck(d.ID)
	p := Prompt{Text: text, Origin: d.Origin}
	if d.User {
		// The user's word: its user item carries the delivery's id.
		p.MessageID = d.ID
	}
	err = m.sendPrompt(ctx, l, p, sendOptions{messageID: d.ID, newTurn: true})
	if err != nil {
		forget()
	}
	if errors.Is(err, provider.ErrBusy) {
		return nil, nil, nil, NotNowBusy, nil
	}
	if errors.Is(err, provider.ErrInputInUse) {
		// The user typed into the box between the gate and the typing, or
		// during it: nothing was submitted, and it waits as for the gate.
		return nil, nil, nil, NotNowTyping, nil
	}
	if err != nil {
		return nil, nil, nil, "", err
	}
	if !d.User {
		it := l.item(d.ID, koewire.ChatItemKindPeer, at)
		it.Peer = peerOf(d.ID, d)
		m.publishChat(it)
	}
	return l, ack, forget, "", nil
}

// awaitDelivered waits for the agent's acknowledgement of the message
// messageID typed into l (ack), up to DeliverTimeout or ctx's end: nil when
// it took it, else a *DeliveryError with the reason.
func (m *Manager) awaitDelivered(ctx context.Context, l *liveSession, messageID string, ack <-chan ackOutcome) error {
	deadline := make(chan struct{})
	t := m.cfg.AfterFunc(DeliverTimeout, func() { close(deadline) })
	defer t.Stop()
	fail := func(reason error) error { return m.notDelivered(l, messageID, reason) }
	var out ackOutcome
	select {
	case out = <-ack:
	case <-l.stopped:
	case <-deadline:
	case <-ctx.Done():
	}
	if out == 0 {
		// The outcome may have come with the end of the wait.
		select {
		case out = <-ack:
		default:
		}
	}
	switch out {
	case ackTaken:
		return nil
	case ackNotSent:
		return fail(ErrPromptNotSent)
	case ackDropped:
		return fail(ErrTurnDropped)
	case ackCancelled:
		return fail(errCancelledDrop)
	case ackInterrupted:
		return fail(ErrTurnInterrupted)
	case ackStopped:
		return fail(ErrSessionStopped)
	}
	select {
	case <-l.stopped:
		return fail(ErrSessionStopped)
	default:
	}
	m.unacknowledged(l, messageID)
	return fail(ErrNotAcknowledged)
}

// unacknowledged ends the turn of the message messageID, typed into l's
// agent terminal and given up on: an agent that gave no sign of taking it
// works on nothing, and its text may only be in the input box. The session
// is at rest again and the next message may go, with that text emptied
// first (discardLeftInBox). A turn the agent works in goes on, and the
// agent taking the message late opens its turn again. An agent that takes
// messages through its API accepted this one, so its turn goes on until the
// agent ends it.
func (m *Manager) unacknowledged(l *liveSession, messageID string) {
	if snap, ok := m.Session(l.id); ok && typesPrompts(snap) {
		l.applyAccepted(PromptUnacknowledged(messageID), nil)
	}
}

// discardLeftInBox tells the agent's provider, before the engine types
// anything, that its input box holds nothing but a prompt of the engine's
// that the agent never took (Context.LeftInBox): it empties the box first,
// so that what is typed is not glued to it. With keys of a client's typed
// there and not sent (Manager.unsent) the box is the user's, and stays.
func (l *liveSession) discardLeftInBox() {
	d, ok := l.ps.(provider.InputDiscarder)
	if _, ctx := l.snapshot(); !ok || !ctx.LeftInBox || l.m.unsentLine(l.id) {
		return
	}
	d.DiscardInput()
}

// errCancelledDrop is ErrTurnDropped when the user cancelled the turn
// (EvUserCancelled) before the agent dropped it: the user's Esc, no
// block.
var errCancelledDrop = fmt.Errorf("%w by the user's cancel", ErrTurnDropped)

// notDelivered is the one answer of a message typed into l that the agent
// did not take, with the reason why: a *DeliveryError, and the session
// blocked with message_not_delivered (signal engine) when the agent said
// so: the message went nowhere (ErrPromptNotSent) or the agent dropped its
// turn unread with no cancel of the user's before (ErrTurnDropped). A
// message the agent gave no sign of taking by DeliverTimeout
// (ErrNotAcknowledged) is only unacknowledged: that is time, not a signal
// of the agent's, which may still take it late, so it blocks nothing
// (unacknowledged: nor does its turn hold the session). An
// interrupted turn and a stopped session leave no block: the user, or the
// session's end, said why.
func (m *Manager) notDelivered(l *liveSession, messageID string, reason error) error {
	m.cfg.Log.Warn("message not delivered", "session", l.id, "message_id", messageID, "reason", reason)
	if blocksDelivery(reason) {
		if err := m.setBlock(l.id, Block{Reason: koewire.SessionBlockReasonMessageNotDelivered, Signal: provider.SignalEngine}); err != nil {
			m.cfg.Log.Warn("message not delivered: block not saved", "session", l.id, "err", err)
		}
	}
	return &DeliveryError{SessionID: l.id, MessageID: messageID, Reason: reason}
}

// blocksDelivery reports whether a message not delivered for reason
// leaves its session blocked (notDelivered).
func blocksDelivery(reason error) bool {
	switch {
	case reason == errCancelledDrop:
		return false
	case errors.Is(reason, ErrPromptNotSent), errors.Is(reason, ErrTurnDropped):
		return true
	}
	return false
}

// deliveredBody is the text of delivery d as it reaches the agent, before
// any mark: an agent's text (another session's message, Koe's own) cannot
// pass for the engine's [KoeCode] header (provenance.Neutralize). The
// engine's own texts (its notices) and the user's
// prompts are left as they are. The chat's item keeps the text as sent.
func deliveredBody(d Delivery) string {
	if d.Origin.Kind == provenance.KindSession || d.Origin.Kind == provenance.KindKoe {
		return provenance.Neutralize(d.Text)
	}
	return d.Text
}

// peerOf is the peer of the chat item of delivery d, whose id is id.
func peerOf(id string, d Delivery) *koewire.ChatPeer {
	text := strings.TrimSpace(d.Text)
	if d.Origin.Kind == provenance.KindSession {
		return &koewire.ChatPeer{MessageID: id, Text: text, PeerKind: koewire.ChatPeerKindSession,
			SessionName: koewire.OptString(d.Origin.SenderName)}
	}
	if d.Origin.Kind == provenance.KindKoe {
		return &koewire.ChatPeer{MessageID: id, Text: text, PeerKind: koewire.ChatPeerKindKoe}
	}
	if rest, ok := strings.CutPrefix(text, provenance.AppMessageTag); ok {
		text = strings.TrimSpace(rest)
	}
	return &koewire.ChatPeer{MessageID: id, Text: text, PeerKind: koewire.ChatPeerKindApp}
}

// typesPrompts tells whether the engine's messages to s are typed into its
// agent's terminal, under MayType: an agent with a terminal and no
// internal way for them (koewire.ProviderCapabilityInternalMessages). The
// others get a new turn of their agent, and nothing touches an input box.
func typesPrompts(s koewire.Session) bool {
	return slices.Contains(s.ProviderCapabilities, koewire.ProviderCapabilityPTYTerminal) &&
		!slices.Contains(s.ProviderCapabilities, koewire.ProviderCapabilityInternalMessages)
}

// maxOwn bounds the ids ownMessage remembers per session.
const maxOwn = 64

// addOwn remembers id as a message the engine delivered on its own.
func (l *liveSession) addOwn(id string) {
	l.ownMu.Lock()
	defer l.ownMu.Unlock()
	if len(l.own) >= maxOwn {
		l.own = l.own[1:]
	}
	l.own = append(l.own, id)
}

// ownMessage tells whether id is a message the engine delivered on its
// own (addOwn).
func (l *liveSession) ownMessage(id string) bool {
	l.ownMu.Lock()
	defer l.ownMu.Unlock()
	return slices.Contains(l.own, id)
}

// NeutralizedPrompt is text the engine types into a terminal agent, unable
// to change the CLI's mode: Claude Code runs a prompt opening with «!» as
// a shell command and one opening with «/» as a slash command («#» was
// its memory mode), with no permission asked. It trims the input on
// submit and strips invisible characters, so no blank or invisible prefix
// stops it: such a text gets the word «Message:» before it. Any other text
// is left as it is.
func NeutralizedPrompt(text string) string {
	rest := strings.TrimLeftFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.In(r, unicode.Cf) })
	if rest != "" && strings.ContainsRune("!/#", rune(rest[0])) {
		return "Message: " + rest
	}
	return text
}
