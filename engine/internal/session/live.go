// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// liveSession is a running session: its provider session, terminals, FSM
// and the part of its state that does not come from the FSM.
type liveSession struct {
	m  *Manager
	id string
	// agent is the catalogue id of the session's agent (Config.OnHook).
	agent string
	// orchestrator: the session is Koe, whose provider.AlwaysAskedTools
	// are Koe's (alwaysAsked).
	orchestrator bool
	// deliverMu keeps one DeliverMessage to the session at a time: the
	// first opens its turn before the next looks. Another session's
	// delivery never waits for it.
	deliverMu   sync.Mutex
	watchingBox atomic.Bool // one output watcher while the editor holds input
	// A terminal may refuse a prompt while typing. The first of a
	// successful write and an early acknowledgement publishes its row.
	pendingRows sync.Map // message id -> func() (sync.OnceFunc)
	// clearErr is what became of the last pending clear runHeldClear ran
	// (nil: it cleared), for a RequestClear the queue's run went before.
	// Guarded by deliverMu.
	clearErr error

	cwd string
	// realCwd is cwd with its symbolic links resolved, the folder an
	// agent that goes by real paths knows (provider.RealPaths).
	realCwd string
	fsm     *Machine
	// knowledge is the project whose knowledge the session loads, "" for
	// the global one alone (knowledgeProject).
	knowledge string

	// Set before ready closes. Never retain another copy of MCP credentials.
	userMCP [32]byte
	ps      provider.Session
	// hosted is set once the session's owner is open in the host: stop
	// closes it.
	hosted bool
	// agentWait is the on-demand agent terminal placed with no process
	// while its launch was not ready (Manager.Terminal), and waitConv the
	// conversation it waits for. Under the manager's onDemand lock.
	agentWait *term.Terminal
	waitConv  string

	// answering serialises the answers to the open prompt (permission,
	// question): each sees what the one before it left.
	answering sync.Mutex
	// answerGate holds the provider's events while an answer is in flight
	// (write lock) until its outcome is applied, so clients see the answer
	// before what the agent does next, as with the app. OpenCode streams
	// the rest of the turn while its HTTP reply is still open; without the
	// gate, processing_finished would reach clients before permission_result.
	answerGate sync.RWMutex
	// mu serialises FSM input, extras and the Session they derive, so
	// patches are published in the order they happened.
	mu     sync.Mutex
	extras liveExtras
	// asks are the handles of the session's ask_user calls by tool_use_id
	// (askuser.go), under mu; each one's question is an entry of the queue.
	asks map[string]*engineAsk
	// approvals are the handles of the calls of a KoeCode tool that always
	// asks which wait for the user, by tool_use_id, and consents the
	// agent's own cards about such calls (alwaysasked.go), under mu.
	approvals map[string]*engineApproval
	consents  []*consent
	// accepted are the provenances of the prompts the agent accepted whose
	// opening input has not come yet (Manager.promptAccepted; a zero origin
	// when the engine did not type the prompt), oldest first: the opening
	// input of each takes its own by its text (takeAccepted). The agent may
	// accept the next prompt before the engine handles the first one's
	// events, so one slot would give the first turn the second's.
	accepted []acceptedPrompt
	// lastPrompt is the last prompt the agent accepted (Manager.LastPrompt);
	// nil until it accepts one.
	lastPrompt *LastPrompt
	// reloadPending: the knowledge the session loads changed and the
	// agent has not been told yet (it is, once idle: flushReload).
	reloadPending bool
	// koeNotes are Koe's notes on the open questions, by request id, under
	// mu (route.go).
	koeNotes map[string]string
	// acks are the waits for the agent's acknowledgement of the prompts
	// the engine typed on its own, by message id (awaitAck), under mu.
	acks map[string]chan ackOutcome

	// own are the ids of the messages the engine delivered on its own
	// (DeliverMessage), whose chat item is a peer one (ownMessage).
	ownMu sync.Mutex
	own   []string

	// thread is the plan and the thinking of the session's turns
	// (thread.go), under mu.
	thread threadState

	// anonTools are the running tool calls without tool_use_id, by tool
	// (pump only).
	anonTools map[string][]string
	// toolStarts are when the engine first saw each running tool call, by
	// chat item id, for its duration (thread.go; pump only).
	toolStarts map[string]time.Time

	// pump-only state. sawEnded: the agent reported its end (EvEnded);
	// endedOrderly: an end that was no restart in place, after which its
	// exit is no crash.
	lastHook     provider.Event
	sawEnded     bool
	endedOrderly bool
	pumpEnded    chan struct{}

	// ready is closed once start has finished, well or not; startErr
	// (set before) tells which. Until then ps, terms and the pump may not
	// exist yet, so whoever needs them waits for ready.
	ready    chan struct{}
	startErr error

	stopOnce sync.Once
	stopped  chan struct{} // closed once stop began
	done     chan struct{} // closed once fully stopped
}

// waitReady waits until start has finished. It returns ErrNotRunning when
// start failed, or ctx's error when ctx ends first.
func (l *liveSession) waitReady(ctx context.Context) error {
	select {
	case <-l.ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	if l.startErr != nil {
		return ErrNotRunning
	}
	return nil
}

// apply feeds in to the FSM (Kind 0: none), updates the extras, publishes
// the chat items (before the patch they explain), gives each request the
// transition closed its outcome on its chat item, and writes the result to
// the session's Session, which publishes session.patch when something
// changed; then it acts on the transition's effects. It reports whether
// the FSM took in (true for no input). It is the only writer of the
// pending queue, all under l.mu.
func (l *liveSession) apply(in Input, update func(*liveExtras), items ...koewire.ChatItem) bool {
	return l.send(in, update, false, items...)
}

// applyAccepted is apply that updates the extras only when the FSM took in:
// an end the table refuses (a record replayed, no turn open) changes
// nothing.
func (l *liveSession) applyAccepted(in Input, update func(*liveExtras)) bool {
	return l.send(in, update, true)
}

func (l *liveSession) send(in Input, update func(*liveExtras), onlyAccepted bool, items ...koewire.ChatItem) bool {
	var effects []Effect
	var closed []Closed
	var ended *TurnEnded
	accepted := true
	l.mu.Lock()
	stBefore, ctxBefore := l.fsm.Snapshot()
	if in.Kind != 0 {
		if in.At.IsZero() {
			in.At = l.m.cfg.Now()
		}
		res, ok := l.fsm.Send(in)
		accepted = ok
		switch {
		case !ok:
			// Every input the table refuses, with the state that refused
			// it: a stream the table does not expect shows here.
			l.m.cfg.Log.Info("input refused", "session", l.id, "state", string(stBefore), "input", in.String())
		case res.State != stBefore:
			// Every change of state, so a session left in one can be
			// traced from engine.log (a session can otherwise stay
			// «processing» after its Stop with nothing to say why).
			l.m.cfg.Log.Info("session state", "session", l.id, "from", string(stBefore), "to", string(res.State), "input", in.String())
		}
		if ok {
			effects = res.Effects
			closed = res.Closed
			if t := res.Context.Turn; t.Open && (!ctxBefore.Turn.Open || !ctxBefore.Turn.At.Equal(t.At)) {
				// A new turn: its first plan is another item (thread.go).
				l.thread.turns++
			}
			if takesPrompt(in) {
				// The agent took a new prompt: a block of a turn leaves
				// (block.go), in the projection below.
				l.m.dropBlock(l.id, turnBlock)
			}
			if endsRetry(in) {
				// The agent's retry is over: its turn moves on, or failed
				// for good (whose block the turn's end leaves).
				l.extras.Retry = nil
			}
			l.settleAcks(in, ctxBefore.Turn, res.Context.Turn, res.State)
			if ctxBefore.Turn.Open && !res.Context.Turn.Open {
				l.forgetConsentsLocked()
				// A failed turn, or one the automatic mode denied something
				// in, blocks the session, in the projection below, with the
				// patch that ends it.
				switch t := res.Context.Turn; {
				case t.Failed():
					if err := l.m.putBlock(l.id, failedBlock(t)); err != nil {
						l.m.cfg.Log.Warn("failed turn: block not saved", "session", l.id, "err", err)
					}
				case t.AutoModeBlocked():
					b := Block{Reason: koewire.SessionBlockReasonAutoModeDenied, Signal: provider.SignalEngine}
					if err := l.m.putBlock(l.id, b); err != nil {
						l.m.cfg.Log.Warn("auto mode denial: block not saved", "session", l.id, "err", err)
					}
				}
				if t := res.Context.Turn; t.Ran() {
					e := turnEndedOf(l.id, t)
					ended = &e
				}
			}
		}
	}
	if accepted || !onlyAccepted {
		if update != nil {
			update(&l.extras)
		}
		if st := l.fsm.State(); ended != nil || st == StateEnded || st == StateDisconnected {
			// An elicitation lives within its turn and its process: the
			// CLI's Stop, StopFailure or interrupt, or its end, closes it.
			// So does the agent's own retry of the turn.
			l.extras.Elicitation = false
			l.extras.Retry = nil
			// A stretch of thinking ends with its turn or its process,
			// before what ended them.
			if th, ok := l.closeThoughtLocked(nil); ok {
				items = append([]koewire.ChatItem{th}, items...)
			}
		}
		if st := l.fsm.State(); stBefore.IsActive() && !st.IsActive() {
			for _, card := range l.m.RecentChat(l.id) {
				if card.Subagent != nil && card.Subagent.Running {
					items = append(items, finishedChild(card))
				}
			}
		}
		for _, it := range items {
			l.m.publishChat(it)
		}
	}
	l.closeRequests(closed)
	st, ctx := l.fsm.Snapshot()
	l.projectLocked(st, ctx)
	l.mu.Unlock()
	l.act(effects)
	if ended != nil {
		// After the turn's chat items and the patch that closed it: one
		// end each time the record closes, as only this transition closed
		// it (a turn reopened when its prompt is taken late closes again).
		l.m.endTurn(*ended)
	}
	l.m.inputChanged(l.id)
	return accepted
}

// projectLocked writes the session's Session from st, ctx, the extras and
// Koe's note on the request shown; session.patch is published when
// something changed. Under l.mu.
func (l *liveSession) projectLocked(st State, ctx Context) {
	note := l.koeNoteLocked(ctx)
	x := l.extras
	k := l.m.keptOf(l.id)
	l.m.apply(l.id, func(s *koewire.Session) { projectLive(s, st, ctx, x, note, k) })
}

// turnState is the session's state and its current or last turn: the one
// record every reader of the turn goes by.
func (l *liveSession) turnState() (State, Turn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ctx := l.fsm.Snapshot()
	return st, ctx.Turn
}

// snapshot is the session's state and context, under l.mu.
func (l *liveSession) snapshot() (State, Context) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fsm.Snapshot()
}

// agentRunsTurn reports whether the open turn is one the agent confirmed
// it runs (its prompt hook, its output): a prompt the engine typed and the
// agent never took is not.
func (l *liveSession) agentRunsTurn() bool {
	_, t := l.turnState()
	return t.Open && t.Confirmed
}

// acceptedPrompt is a prompt the agent accepted, with its provenance, until
// the opening input that reports it takes it.
type acceptedPrompt struct {
	text   string
	origin provenance.Origin
}

// maxAccepted bounds liveSession.accepted: an acceptance no input ever
// takes (a late hook that opens nothing) is dropped once newer ones pile
// up behind it.
const maxAccepted = 8

// noteAccepted keeps the provenance o of the prompt text the agent
// accepted, for the opening input that reports it (takeAccepted).
func (l *liveSession) noteAccepted(text string, o provenance.Origin) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.accepted = append(l.accepted, acceptedPrompt{text: text, origin: o})
	if n := len(l.accepted) - maxAccepted; n > 0 {
		l.accepted = slices.Delete(l.accepted, 0, n)
	}
}

// takeAccepted is the provenance of the accepted prompt text, for the
// opening input that reports it: the oldest acceptance of that text, which
// goes, with those before it (the agent reports its prompts in the order
// it accepts them, so nothing will take them). An input that names no
// prompt, or one the engine heard of under another text, takes the last
// acceptance, and every one goes.
func (l *liveSession) takeAccepted(text string) provenance.Origin {
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := slices.IndexFunc(l.accepted, func(a acceptedPrompt) bool { return a.text == text }); text != "" && i >= 0 {
		o := l.accepted[i].origin
		l.accepted = slices.Delete(l.accepted, 0, i+1)
		return o
	}
	var o provenance.Origin
	if n := len(l.accepted); n > 0 {
		o = l.accepted[n-1].origin
	}
	l.accepted = nil
	return o
}

// act carries out the effects of a transition.
func (l *liveSession) act(effects []Effect) {
	for _, e := range effects {
		switch e {
		case EffectTurnFinished:
			l.m.markAwaitingReply(l.id)
		case EffectClearAwaitingReply:
			l.m.clearAwaitingReply(l.id)
		}
	}
}

// pump translates the provider's events until its session is closed.
func (l *liveSession) pump() {
	defer close(l.pumpEnded)
	for ev := range l.ps.Events() {
		l.answerGate.RLock()
		l.handle(ev)
		l.answerGate.RUnlock()
	}
}

// watchExit stops the session when the agent ends by itself.
func (l *liveSession) watchExit() {
	select {
	case <-l.ps.Done():
		_ = l.stopAs(true)
	case <-l.stopped:
	}
}

// stop ends the session once: terminals (process groups), provider
// session, event pump; then the final state. Every caller waits for it. A
// session still starting is stopped once its start finishes; one whose
// start failed was already cleaned up by it (ErrNotRunning).
func (l *liveSession) stop() error { return l.stopAs(false) }

// stopAs is stop; exited says the agent ended by itself (watchExit). When
// the stop that runs is that one, and the agent had not reported an
// orderly end of its own (EvEnded, as /exit's), nor is the engine shutting
// down, the session stays blocked with agent_exited, in the same
// projection that shows it stopped. After an orderly end, the user's own
// stop, the block it kept leaves instead.
func (l *liveSession) stopAs(exited bool) error {
	<-l.ready
	if l.startErr != nil {
		return ErrNotRunning
	}
	var err error
	l.stopOnce.Do(func() {
		close(l.stopped)
		if l.hosted {
			err = l.m.procs.CloseOwner(context.Background(), host.SessionOwner(l.id))
		}
		if l.ps != nil {
			if cerr := l.ps.Close(); err == nil {
				err = cerr
			}
		}
		<-l.pumpEnded
		var items []koewire.ChatItem
		if !l.sawEnded {
			items = append(items, l.status(koewire.ChatStatusCodeSessionEnded, "", time.Time{}))
		}
		switch {
		case exited && l.endedOrderly:
			// An orderly end of the agent's own (/exit) is the user
			// stopping the session, as Close: a block of a turn leaves.
			l.m.dropBlock(l.id, anyBlock)
		case exited && !l.m.isClosed():
			l.m.cfg.Log.Info("agent exited", "session", l.id)
			if perr := l.m.putBlock(l.id, exitedBlock("")); perr != nil {
				l.m.cfg.Log.Warn("agent exited: block not saved", "session", l.id, "err", perr)
			}
		}
		l.apply(SessionEnded(), func(x *liveExtras) { *x = liveExtras{} }, items...)
		m := l.m
		if id := l.ps.AgentSessionID(); id != "" {
			l.saveAgentID(id)
		}
		m.mu.Lock()
		if m.live[l.id] == l {
			delete(m.live, l.id)
		}
		// Stopped with the engine (Shutdown), it stays open for the next
		// start; any other stop closes it.
		shuttingDown := m.closed
		m.mu.Unlock()
		m.inputChanged(l.id)
		if !shuttingDown {
			m.setOpen(l.id, false)
		}
		m.prov.Forget(l.id)
		m.forgetTyped(l.id)
		close(l.done)
	})
	<-l.done
	return err
}

// autoModeDenied marks the open turn with the denial ev of the agent's
// automatic mode, when it is of the main thread (a subagent's denial is
// its own business): a turn that ends with it leaves the session blocked
// (Turn.AutoModeBlocked). A turn already closed is not marked.
func (l *liveSession) autoModeDenied(ev provider.Event) {
	if ev.SubagentID == "" {
		l.applyAccepted(AutoModeDenied(), nil)
	}
}

// handle turns one provider event into FSM input, chat items and changes
// of the session's Session.
func (l *liveSession) handle(ev provider.Event) {
	m, id := l.m, l.id
	// A hook is logged once, by the event that carries its body: one it
	// caused with none (a request it closed) is not the hook again.
	if ev.HookName != "" && len(ev.Raw) > 0 && !l.sameHook(ev) && m.cfg.OnHook != nil {
		m.cfg.OnHook(id, l.agent, ev.HookName, ev.Raw, ev.Time)
	}
	l.lastHook = ev
	if startsThread(ev) {
		// What the main thread does next closes its stretch of thinking,
		// whose item goes before this event's.
		l.closeThought()
	}

	switch ev.Kind {
	case provider.EvStarted:
		l.sawEnded, l.endedOrderly = false, false
		l.saveAgentID(ev.AgentSessionID)
		input := imageInput(l.ps)
		m.apply(id, func(s *koewire.Session) {
			s.ImageInput = nil
			if input {
				s.ImageInput = new(true)
			}
			if ev.Model != "" {
				s.Model = koewire.OptString(ev.Model)
			}
		})
		// A cleared context is a new conversation, whose usage starts
		// again; a compacted one goes on (usage.go).
		if ev.Source == provider.SourceClear {
			m.resetUsage(id)
		}
		if ev.Source == provider.SourceClear && !ev.FromTerminal {
			m.endOnDemandTerminal(id, l)
		}
		// The status item names how the agent started (Claude Code's
		// SessionStart source: startup, resume, clear, compact).
		st := l.status(koewire.ChatStatusCodeSessionStarted, ev.Source, ev.Time)
		in := SessionConnected(ev.AgentSessionID, ev.Source)
		items := []koewire.ChatItem{st}
		if state, ctx := l.snapshot(); state == StateProcessing && newConversationEndsTurn(in, ctx) && ctx.Turn.PromptID != "" {
			// The prompt the agent never took ends with the turn
			// (fsm.go): its item shows it discarded.
			turn := ctx.Turn
			it := chatItem(id, turn.PromptID, koewire.ChatItemKindUser, time.Time{})
			it.User = &koewire.ChatUser{Text: turn.PromptText, Delivery: koewire.ChatUserDeliveryDiscarded}
			if prev, ok := m.chat.item(id, turn.PromptID); ok && prev.User != nil {
				it.User.Text = prev.User.Text
				it.User.Images = prev.User.Images
			}
			items = append(items, it)
		}
		l.apply(in, nil, items...)

	case provider.EvLaunchChanged:
		// Not a turn event: no FSM input, no chat item, no patch. The
		// waiting agent terminal may start (terminals.go).
		m.launchChanged(id, l, ev.AgentSessionID)

	case provider.EvEnded:
		// A conversation that ends to restart in place (/clear, an
		// in-process /resume) is no stop: the session runs on, holding its
		// input until the new conversation's EvStarted.
		l.sawEnded, l.endedOrderly = true, EndsOrderly(ev)
		in := SessionEnded()
		if ev.Restart {
			in = SessionRestarting()
		}
		l.apply(in, notHolding, l.status(koewire.ChatStatusCodeSessionEnded, ev.Reason, ev.Time))

	case provider.EvFailed:
		// The agent's failure of its open turn, before the turn's end:
		// the turn ends failed, and the session blocked (send).
		it := l.item("", koewire.ChatItemKindError, ev.Time)
		it.Error = &koewire.ChatError{Message: ev.Error}
		l.apply(TurnFailed(ev.Error.Text, ev.External, ev.RetryAt, signalOr(ev.Signal, provider.SignalProtocol)), nil, it)

	case provider.EvRetrying:
		// The agent retries its open turn on its own after its limit, its
		// service's failure or no answer from it: blocked with that reason
		// (the network's shows as the service's) while it waits
		// (live only; the turn's next activity or its end clears it). No
		// turn open, or a cause that is no block: nothing changes.
		l.apply(Input{}, func(x *liveExtras) {
			if _, ctx := l.fsm.Snapshot(); !ctx.Turn.Open {
				return
			}
			var since int64
			if x.Retry != nil {
				since = x.Retry.Since
			} else {
				since = m.cfg.Now().UnixMilli()
			}
			if b, ok := retryBlock(ev, since); ok {
				x.Retry = &b
				m.cfg.Log.Info("agent retries", "session", id, "reason", string(b.Reason), "retry_at", b.RetryAt)
			}
		})

	case provider.EvNotification:
		// A status line of the engine's about the session (a user MCP
		// server the agent cannot take): a line in the chat, nothing else.
		if ev.Source == provider.StatusLineSource && ev.Error.Text != "" {
			it := l.item("", koewire.ChatItemKindError, ev.Time)
			it.Error = &koewire.ChatError{Message: ev.Error}
			l.apply(Input{}, nil, it)
		}

	case provider.EvPromptSubmitted:
		// The user wrote to the session, from any client or in its
		// terminal: it no longer waits for a reply. The agent took the
		// prompt: its turn is confirmed, with the provenance the engine
		// knew it by. (It may be a cancelled turn's own, late: that turn
		// stays closed.)
		l.promptDelivered(ev)
		l.apply(PromptAccepted(ev.MessageID, ev.Text, l.takeAccepted(ev.Text)), notHolding)
		m.clearAwaitingReply(id)
		m.markActivity(id, ev.Time)

	case provider.EvPromptAbsorbed:
		// Written while the agent worked: the running turn takes it, so
		// nothing starts; the chat shows it and the turn lists it among
		// its prompts (its turn_ended names it).
		l.promptDelivered(ev)
		in := Input{}
		if ev.MessageID != "" {
			in = PromptAbsorbed(ev.MessageID)
			if l.ownMessage(ev.MessageID) {
				// The engine's message in the turn (DeliverInTurn): the
				// turn takes its provenance, which marks it mixed.
				in.Provenance = l.takeAccepted(ev.Text)
			}
		}
		l.apply(in, notHolding)
		m.clearAwaitingReply(id)
		m.markActivity(id, ev.Time)

	case provider.EvTurnInterrupted:
		// The agent's own end of an interrupted turn (a cancel, or Escape
		// typed in its terminal). Dropped: it dropped the turn before any
		// output, so it never read the prompt, which the chat keeps, marked,
		// so the user sees what they cancelled.
		// A record that finds no turn (replayed, or after a Stop) is a
		// refused input and changes nothing.
		if !ev.Dropped {
			l.applyAccepted(TurnInterrupted(), nil)
			break
		}
		// The prompt's item: the one the agent named, else the open turn's
		// own. A dropped compaction typed in the terminal names none and
		// has no turn: the last turn's prompt was read, and stays as it is.
		msgID := ev.MessageID
		_, turn := l.turnState()
		if msgID == "" && turn.Open {
			msgID = turn.PromptID
		}
		// The item is the turn's: it goes out with the transition that
		// ends the turn, before its session.turn_ended.
		var discarded []koewire.ChatItem
		if it, ok := m.chat.item(id, msgID); ok && it.User != nil && it.User.Delivery != koewire.ChatUserDeliveryDiscarded {
			u := *it.User
			u.Delivery = koewire.ChatUserDeliveryDiscarded
			it.User = &u
			discarded = append(discarded, it)
		}
		// The agent's interrupt ended the prompt's turn before it said it
		// dropped the prompt (Claude Code's Interrupt hook comes before the
		// prompt is back in its input box, and cannot tell a turn with no
		// output yet from one whose first reply streams): that turn stays
		// ended as it was, and so does the next one the engine may have
		// opened meanwhile (a queued message goes as soon as a turn ends).
		// Only the prompt is marked.
		endedBefore := !turn.Open && turn.End == TurnEndInterrupted && turn.Holds(msgID)
		if endedBefore || turn.Open && msgID != "" && !turn.Holds(msgID) {
			if len(discarded) > 0 {
				l.send(Input{}, nil, false, discarded...)
				m.cfg.Log.Info("prompt dropped after its interrupted turn", "session", id, "message_id", msgID)
			}
			break
		}
		if l.send(TurnDropped(), nil, true, discarded...) {
			m.cfg.Log.Info("turn dropped", "session", id, "message_id", msgID)
		}

	case provider.EvPromptFailed:
		// A prompt the agent held (a dialog of its own was open, or it asked
		// the user something) could not be typed once it closed: as when
		// typing fails at once (Manager.sendPrompt), its record goes, the
		// turn it opened ends with no «turn finished», and the error says
		// why.
		m.prov.Consume(id, ev.Text)
		if ev.MessageID == "" && ev.Text == provider.ClearCommand {
			// The /clear of session.clear: no new conversation comes.
			l.applyAccepted(ClearNotSent(), nil)
		}
		if ev.Stopped {
			// The user's cancel withdrew it: no error, and its item shows
			// it discarded.
			m.cfg.Log.Info("prompt withdrawn by a cancel", "session", id, "message_id", ev.MessageID)
			in := Input{}
			if ev.TurnOpened {
				in = PromptNotSent(ev.MessageID, ev.Text)
			}
			l.apply(in, nil)
			l.promptShown(ev.MessageID, koewire.ChatUserDeliveryDiscarded)
			break
		}
		// The session is blocked with message_not_delivered, in the same
		// projection that ends the turn.
		m.cfg.Log.Info("prompt not typed", "session", id, "message_id", ev.MessageID, "err", ev.Message)
		m.markNotDelivered(id)
		in := Input{}
		if ev.TurnOpened {
			in = PromptNotSent(ev.MessageID, ev.Text)
		}
		l.apply(in, nil)
		m.publishError(id, errors.New(ev.Message))

	case provider.EvDialog:
		l.apply(Input{}, func(x *liveExtras) {
			x.Dialog, x.DialogSignal = ev.Dialog, ev.Signal
			if ev.Dialog == provider.DialogNone {
				x.DialogSignal = provider.SignalNone
			}
		})

	case provider.EvPeerMessageHeld:
		// A Notification for a permission the session already shows is
		// not a held message.
		l.apply(Input{}, func(x *liveExtras) {
			x.HoldingPeerMessage = ev.Held && l.fsm.State() != StateAwaitingPermission
			x.HeldSignal = provider.SignalNone
			if x.HoldingPeerMessage {
				x.HeldSignal = ev.Signal
			}
			m.cfg.Log.Info("peer message held", "session", id, "held", x.HoldingPeerMessage)
		})

	case provider.EvProcessingStarted:
		// The agent's start of a turn, with the prompt its hook named, if
		// any: a cancelled prompt's late hook is that turn's own.
		l.apply(AgentStarted(ev.MessageID, ev.Text), nil)

	case provider.EvProcessingFinished:
		if ev.Failure != "" {
			m.cfg.Log.Info("turn failed", "session", id, "error", ev.Failure, "cause", string(ev.External))
			in := ProcessingFailed(ev.Failure)
			in.External, in.RetryAt, in.Signal = ev.External, ev.RetryAt, signalOr(ev.Signal, provider.SignalHook)
			l.apply(in, nil)
			break
		}
		if ev.BackgroundKnown {
			// What runs on goes in before the end, so the turn ends
			// straight into waiting for it: an idle moment between them
			// would hand the turn's end to Koe and the user.
			ids := make([]string, 0, len(ev.Background))
			for _, b := range ev.Background {
				ids = append(ids, b.ID)
				if b.Kind == "subagent" {
					m.publishChat(l.childCard(b, "", ev.Time))
				}
				m.cfg.Log.Info("background work runs on", "session", id, "task", b.ID, "kind", b.Kind)
			}
			l.apply(BackgroundListed(ids), nil)
		}
		l.apply(ProcessingFinished(), nil)

	case provider.EvElicitation:
		// Its own extra, apart from Dialog: a screen dialog closing does
		// not close it, nor it one. The turn's or the session's end clears
		// it too (send).
		l.apply(Input{}, func(x *liveExtras) {
			x.Elicitation = ev.Held
			m.cfg.Log.Info("elicitation", "session", id, "open", ev.Held, "server", ev.Source)
		})

	case provider.EvBackgroundTurnStarted:
		// A prompt the user did not write: a [KoeCode] message, a peer
		// message or a task notification.
		from := ev.HookName
		if from == "" {
			from = "transcript"
		}
		// From idle it opens a background turn; within an open turn it
		// marks that turn mixed, which keeps its origin.
		state, _ := l.turnState()
		m.cfg.Log.Info("background turn opened", "session", id, "from", from, "state", string(state))
		l.apply(BackgroundTurnStarted(l.takeAccepted(ev.Text)), notHolding)

	case provider.EvToolStarted:
		it := l.toolItem(ev)
		it.Tool.State = koewire.ChatToolStateRunning
		l.toolSeen(it.ID)
		if ev.SubagentID == "" {
			l.apply(ToolStarted(ev.Tool), nil, it)
		} else {
			m.publishChat(it)
		}

	case provider.EvToolUpdated:
		// More of a call before its end (its diff while it waits for a
		// permission): its item changes, nothing else does. A call the
		// chat did not show yet appears running.
		it := l.toolItem(ev)
		if it.Tool.State == "" {
			it.Tool.State = koewire.ChatToolStateRunning
		}
		if it.Tool.State == koewire.ChatToolStateRunning {
			l.toolSeen(it.ID)
		}
		m.publishChat(it)

	case provider.EvPlan:
		if ev.SubagentID == "" {
			l.plan(ev)
		}

	case provider.EvThought:
		if ev.SubagentID == "" {
			l.thought(ev)
		}

	case provider.EvToolFinished, provider.EvPermissionDenied:
		if ev.Kind == provider.EvPermissionDenied && ev.ToolUseID == "" && ev.ToolCallID != "" {
			// A block of no tool call (a Codex network review): no item to
			// mark, only the report of the block.
			m.reportBlock(AutoModeBlock{SessionID: ids.Norm(l.id), ToolCallID: ev.ToolCallID, Tool: ev.Tool, Input: provider.JSONObject(ev.Input), Reason: ev.Reason, SubagentID: ev.SubagentID, At: ev.Time})
			l.autoModeDenied(ev)
			break
		}
		it := l.toolItem(ev)
		if ev.Kind == provider.EvPermissionDenied && it.Tool.State == koewire.ChatToolStateDenied {
			// Another report of a denial already shown (an agent may
			// report one block by two signals): one denial, and a reason
			// the later one brings is kept.
			if ev.Reason != "" && (it.Tool.DenialReason == nil || *it.Tool.DenialReason != ev.Reason) {
				it.Tool.DenialReason = koewire.OptString(ev.Reason)
				m.publishChat(it)
				m.reportBlock(l.block(it, ev))
			}
			break
		}
		l.forgetTool(it.ID, ev.Tool)
		switch {
		case ev.Kind == provider.EvPermissionDenied:
			l.autoModeDenied(ev)
			it.Tool.State = koewire.ChatToolStateDenied
			// The agent's own words for the block, verbatim; none when it
			// gave none.
			it.Tool.DenialReason = koewire.OptString(ev.Reason)
		case ev.Success:
			it.Tool.State = koewire.ChatToolStateSucceeded
		default:
			it.Tool.State = koewire.ChatToolStateFailed
		}
		l.finishTool(it.Tool, it.ID, ev)
		if ev.SubagentID == "" {
			end := ToolFinished(ev.Tool, ev.ToolUseID)
			end.ToolSucceeded = ev.Kind == provider.EvToolFinished && ev.Success
			l.apply(end, nil, it)
			if ev.Launch != nil && ev.Launch.ID != "" && ev.ToolUseID != "" {
				m.publishChat(l.childCard(*ev.Launch, ev.ToolUseID, ev.Time))
			}
		} else {
			m.publishChat(it)
		}
		if ev.Kind == provider.EvPermissionDenied {
			m.reportBlock(l.block(it, ev))
		}

	case provider.EvFilesModified:
		it := l.item("", koewire.ChatItemKindFiles, ev.Time)
		it.Files = &koewire.ChatFiles{Files: ev.Files}
		m.publishChat(it)

	case provider.EvPermissionRequested:
		l.permissionRequested(ev, PendingAgent)

	case provider.EvPermissionResolved:
		// The agent's request closed outside the engine's answer. One the
		// engine already answered is no longer open: the FSM refuses the
		// input, which is logged, and the outcome the answer gave stays.
		l.apply(PermissionResolved(ev.ToolUseID, resolution(ev.Resolution)), nil)

	case provider.EvToolRejected:
		// The user refused a tool: the CLI ends the turn without a Stop
		// hook, as interrupted. (After a cancel the interruption record,
		// EvTurnInterrupted, follows and finds the turn closed.)
		l.apply(TurnInterrupted(), nil)

	case provider.EvCompactingStarted:
		l.apply(CompactingStarted(), nil)

	case provider.EvCompactingFinished:
		l.apply(CompactingFinished(), nil)

	case provider.EvSubagentStarted:
		it := l.childCard(provider.BackgroundTask{ID: ev.SubagentID, AgentType: ev.Source}, "", ev.Time)
		l.apply(SubagentStarted(ev.SubagentID), nil, it)

	case provider.EvSubagentStopped:
		// Only a subagent the chat shows gets its card marked finished.
		// Claude Code also sends SubagentStop at the end of its own
		// internal agents (compaction and other forks), which never send
		// SubagentStart and carry no type: they get no card.
		var items []koewire.ChatItem
		if it, ok := m.chat.item(id, ev.SubagentID); ok && it.Subagent != nil {
			items = append(items, finishedChild(it))
		}
		l.apply(SubagentStopped(ev.SubagentID), nil, items...)

	case provider.EvResponse:
		it := l.item(ev.ID, koewire.ChatItemKindAssistant, ev.Time)
		it.Assistant = &koewire.ChatAssistant{Text: ev.Text}
		l.apply(ResponseReceived(ev.Text), nil, it)

	case provider.EvPeerMessage:
		msgID := ev.ID
		if msgID == "" {
			msgID = ids.UUID()
		}
		it := l.item(msgID, koewire.ChatItemKindPeer, ev.Time)
		it.Peer = &koewire.ChatPeer{MessageID: msgID, Text: ev.Text, PeerKind: ev.PeerKind, SessionName: koewire.OptString(m.nativeSender(ev.Source))}
		// A held message that shows up was approved. What another
		// session, the app or a task says within the turn is not the
		// user's: the turn no longer counts as theirs.
		l.apply(PeerMessage(), notHolding, it)

	case provider.EvContinuedIn:
		// The same conversation under a new id.
		l.saveAgentID(ev.AgentSessionID)

	case provider.EvModelSelected:
		m.apply(id, func(s *koewire.Session) { s.Model = koewire.OptString(ev.Model) })
	case provider.EvUsage:
		if ev.Usage != nil {
			m.apply(id, func(s *koewire.Session) {
				s.Usage = usageAdded(s.Usage, ev.Usage)
			})
		}

	case provider.EvSubscriptionUsage:
		if ev.Subscription != nil && m.cfg.Subscription != nil {
			if rec, ok := m.store.Session(id); ok {
				m.cfg.Subscription(m.agentID(rec), *ev.Subscription)
			}
		}
	}
}

// stopHolding clears a held peer message, if there is one.
func (l *liveSession) stopHolding() {
	l.mu.Lock()
	held := l.extras.HoldingPeerMessage
	l.mu.Unlock()
	if held {
		l.apply(Input{}, notHolding)
	}
}

// promptDelivered shows that a prompt reached the agent. A prompt a client
// sent with an id already has its item, now delivered; one typed in the
// session's terminal gets its item now, under the id the provider gave it
// (the one its history uses), so every client watching the chat sees it
// live.
func (l *liveSession) promptDelivered(ev provider.Event) {
	m := l.m
	if ev.MessageID != "" {
		if l.ownMessage(ev.MessageID) {
			// The engine's own message (DeliverMessage): its peer item is its
			// chat item, never a user one.
			return
		}
		if l.promptShown(ev.MessageID, koewire.ChatUserDeliveryDelivered) {
			return
		}
	}
	// Without an id the provider does not know the prompt as the user's
	// (an engine prompt without one: a digest, a delegation).
	if ev.MessageID == "" || strings.TrimSpace(ev.Text) == "" {
		return
	}
	it := l.item(ev.MessageID, koewire.ChatItemKindUser, ev.Time)
	it.User = &koewire.ChatUser{Text: ev.Text, Delivery: koewire.ChatUserDeliveryDelivered}
	m.publishChat(it)
}

// promptShown shows the delivery of the user's message messageID in its chat
// item, and reports false when it has none.
func (l *liveSession) promptShown(messageID string, delivery koewire.ChatUserDelivery) bool {
	if show, ok := l.pendingRows.Load(messageID); ok {
		show.(func())()
	}
	it, ok := l.m.chat.item(l.id, messageID)
	if !ok {
		return false
	}
	if it.User != nil && it.User.Delivery != delivery {
		u := *it.User
		u.Delivery = delivery
		it.User = &u
		l.m.publishChat(it)
	}
	return true
}

// item is a new chat item of the session; an empty id gets a new one.
func (l *liveSession) item(id string, kind koewire.ChatItemKind, t time.Time) koewire.ChatItem {
	if id == "" {
		id = ids.UUID()
	}
	return chatItem(l.id, id, kind, t)
}

// status is a status item of the session; text, when not empty, is its
// English fallback (for session_started and session_ended, how it started
// or why it ended).
func (l *liveSession) status(code koewire.ChatStatusCode, text string, t time.Time) koewire.ChatItem {
	it := l.item("", koewire.ChatItemKindStatus, t)
	it.Status = &koewire.ChatStatus{Code: code, Text: koewire.OptString(text)}
	return it
}

// toolItem is the chat item of the tool call ev is about: the one already
// published (by tool_use_id; without one, the last running call of the same
// tool) or a new one.
// block is the denial of the tool item it, for Config.OnAutoModeBlock.
func (l *liveSession) block(it koewire.ChatItem, ev provider.Event) AutoModeBlock {
	b := AutoModeBlock{SessionID: ids.Norm(l.id), ToolCallID: it.ID, Tool: ev.Tool, Reason: ev.Reason, SubagentID: ev.SubagentID, At: ev.Time}
	if it.Tool != nil {
		b.Tool = it.Tool.Name
		b.Input = it.Tool.Input
		if it.Tool.DenialReason != nil {
			b.Reason = *it.Tool.DenialReason
		}
	}
	return b
}

func (l *liveSession) toolItem(ev provider.Event) koewire.ChatItem {
	id := ev.ToolUseID
	if id == "" && ev.Kind != provider.EvToolStarted {
		if n := len(l.anonTools[ev.Tool]); n > 0 {
			id = l.anonTools[ev.Tool][n-1]
		}
	}
	if id != "" {
		if it, ok := l.m.chat.item(l.id, id); ok && it.Tool != nil {
			tool := *it.Tool
			if tool.Input == nil {
				tool.Input = provider.JSONObject(ev.Input)
			}
			markApproval(&tool, ev.Approval)
			l.threadTool(&tool, ev)
			it.Tool = &tool
			return it
		}
	}
	if id == "" {
		id = "tool-" + ids.UUID()
		if ev.Kind == provider.EvToolStarted {
			if l.anonTools == nil {
				l.anonTools = map[string][]string{}
			}
			l.anonTools[ev.Tool] = append(l.anonTools[ev.Tool], id)
		}
	}
	it := l.item(id, koewire.ChatItemKindTool, ev.Time)
	it.Tool = &koewire.ChatTool{ToolUseID: ev.ToolUseID, Name: ev.Tool, AgentID: koewire.OptString(ev.SubagentID), Input: provider.JSONObject(ev.Input)}
	markApproval(it.Tool, ev.Approval)
	l.threadTool(it.Tool, ev)
	return it
}

// markApproval marks a tool call the engine approved on its own (no
// permission item was published for it): an event without the mark keeps
// the one an earlier event of the call set.
func markApproval(tool *koewire.ChatTool, how provider.Approval) {
	if how != "" {
		tool.Approval = new(how)
	}
}

// forgetTool drops a finished call without tool_use_id from the running
// ones.
func (l *liveSession) forgetTool(id, tool string) {
	list := l.anonTools[tool]
	for i, x := range list {
		if x == id {
			l.anonTools[tool] = append(list[:i:i], list[i+1:]...)
			return
		}
	}
}

// sameHook tells whether ev is another event of the hook the previous one
// came from (a provider may turn one hook into several events).
func (l *liveSession) sameHook(ev provider.Event) bool {
	p := l.lastHook
	return p.HookName == ev.HookName && p.Time.Equal(ev.Time) && bytes.Equal(p.Raw, ev.Raw)
}

func (l *liveSession) saveAgentID(agentID string) {
	if agentID == "" {
		return
	}
	if _, err := l.m.UpdateSaved(l.id, func(r *Record) bool {
		if r.AgentSessionID == agentID {
			return false
		}
		r.AgentSessionID = agentID
		return true
	}); err != nil && !errors.Is(err, ErrNotFound) {
		l.m.reportError(l.id, fmt.Errorf("agent session id: %w", err))
	}
}

// permissionRequested queues a permission or question request: the
// provider's (EvPermissionRequested) or the engine's own (kind: an
// ask_user call, a call it holds), with its chat item. The session shows the oldest open
// request; each one keeps its own options and chat item. A subagent's
// request (SubagentID) opens no main turn. It reports whether the request
// joined the queue (not when its id is already open).
func (l *liveSession) permissionRequested(ev provider.Event, kind PendingKind) bool {
	if ev.ToolUseID == "" {
		l.m.cfg.Log.Warn("permission request without id", "session", l.id, "tool", ev.Tool)
	}
	ev.Permission = provider.ThreadPermission(ev.Permission)
	p := Pending{RequestID: ids.UUID(), ToolUseID: ev.ToolUseID, ToolCallID: ev.ToolCallID, Kind: kind, Tool: ev.Tool, Message: ev.Permission,
		AllowAlways: ev.AllowAlways && !l.alwaysAsked(ev.Tool), Question: ev.Question, SubagentID: ev.SubagentID, Signal: ev.Signal}
	question := kind == PendingEngineQuestion || p.IsQuestion()
	if p.Options = permissionOptions(ev, question, l.alwaysAsked(ev.Tool)); p.Options != nil {
		p.AllowAlways = hasOptionKind(p.Options, koewire.PermissionOptionKindAllowAlways)
	}
	it := l.item(permItemID(ev.ToolUseID), koewire.ChatItemKindPermission, ev.Time)
	it.Permission = &koewire.ChatPermission{RequestID: p.RequestID, Tool: ev.Tool, Message: ev.Permission, ToolUseID: koewire.OptString(ev.ToolCallID), Options: p.Options}
	if kind == PendingAgent {
		l.noteCard(ev)
	}
	in := Requested(p)
	return l.applyItems(in, it)
}

// alwaysAsked reports whether tool is one the session's role is asked
// about every time (provider.IsAlwaysAsked): the one place, for every
// agent, where no «always» is offered for it (permissionRequested) nor
// passed on to the agent (Manager.AnswerPermission).
func (l *liveSession) alwaysAsked(tool string) bool {
	return provider.IsAlwaysAsked(tool, l.orchestrator)
}

// applyItems is apply that publishes items only when the FSM took in: a
// request reported twice keeps the chat item it has.
func (l *liveSession) applyItems(in Input, items ...koewire.ChatItem) bool {
	return l.send(in, nil, true, items...)
}

// resolution is the outcome a provider's report gives a request's card:
// one the provider cannot tell is closed, not denied.
func resolution(o provider.PermissionOutcome) koewire.ChatPermissionOutcome {
	switch o {
	case provider.PermissionGranted:
		return koewire.ChatPermissionOutcomeAllowed
	case provider.PermissionDenied:
		return koewire.ChatPermissionOutcomeDenied
	}
	return koewire.ChatPermissionOutcomeClosed
}

// permItemID is the chat item of the request toolUseID.
func permItemID(toolUseID string) string { return "perm-" + toolUseID }

// pending is the open request toolUseID.
func (l *liveSession) pending(toolUseID string) (Pending, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ctx := l.fsm.Snapshot()
	return ctx.Find(toolUseID)
}

// openRequest is the open request with the engine's id requestID; none has
// the id "". shown: it is the one the session shows.
func (l *liveSession) openRequest(requestID string) (p Pending, shown, ok bool) {
	if requestID == "" {
		return Pending{}, false, false
	}
	open := l.openRequests()
	i := slices.IndexFunc(open, func(p Pending) bool { return p.RequestID == requestID })
	if i < 0 {
		return Pending{}, false, false
	}
	return open[i], i == 0, true
}

// openRequests are the session's open requests, oldest first.
func (l *liveSession) openRequests() []Pending {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ctx := l.fsm.Snapshot()
	return slices.Clone(ctx.Pending)
}

// closeRequests gives each closed request's chat item its outcome, and
// ends the call that waits on each one the engine holds (l.mu held).
func (l *liveSession) closeRequests(closed []Closed) {
	for _, c := range closed {
		switch c.Kind {
		case PendingEngineQuestion:
			l.closeAsk(c)
		case PendingEngineApproval:
			l.closeApproval(c)
		case PendingAgent:
			l.closeCard(c)
		}
		it, ok := l.m.chat.item(l.id, permItemID(c.ToolUseID))
		if !ok || it.Permission == nil || it.Permission.Outcome != nil {
			continue
		}
		perm := *it.Permission
		outcome := c.Outcome
		perm.Outcome = &outcome
		perm.OptionID = koewire.OptString(c.OptionID)
		it.Permission = &perm
		l.m.publishChat(it)
	}
}

// childCard merges independent start, launch and background-list signals.
// Keep the original anchor and totals when a child resumes. A late launch
// result supplies metadata only and cannot reopen an ended child.
func (l *liveSession) childCard(b provider.BackgroundTask, call string, at time.Time) koewire.ChatItem {
	card, ok := l.m.chat.item(l.id, b.ID)
	if !ok || card.Subagent == nil {
		card = l.item(b.ID, koewire.ChatItemKindSubagent, at)
		card.Subagent = &koewire.ChatSubagent{AgentID: b.ID, SubagentType: "unknown", Running: true}
	}
	sa := *card.Subagent
	if call == "" {
		sa.Running = true
	} else if sa.ToolUseID == "" {
		sa.ToolUseID = call
	}
	if b.AgentType != "" {
		sa.SubagentType = b.AgentType
	}
	if b.Description != "" {
		sa.Description = koewire.OptString(b.Description)
	}
	card.Subagent = &sa
	return card
}

func finishedChild(card koewire.ChatItem) koewire.ChatItem {
	sa := *card.Subagent
	sa.Running, sa.CurrentTool = false, nil
	card.Subagent = &sa
	return card
}
