// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
)

// buildWake is Koe's build phase. On the autonomy store (opened in
// openHost) it makes the delivery service, which hands Koe's delivery
// queue the attention events routed to Koe and the plans' events. Then the
// decision inbox: its service, with the autonomy log, and the decision.*
// and autonomy_log.* methods; and Koe's sends, whose hooks answer the
// sessions' question results. startServices starts them and registers
// their closers.
func (e *engine) buildWake(st *starting) error {
	store := e.autonomy
	// A Koe from before Koe's agent setting keeps the agent it runs on.
	if err := e.mgr.SettleKoeAgent(); err != nil {
		e.log.Error("Koe's agent not saved", "err", err)
	}
	autoLog := autonomy.OpenLog(autonomy.LogConfig{Dir: filepath.Join(e.dirs.State, autonomy.DirName), Log: e.log})
	deps := autonomy.ServiceDeps{
		Store: store, Sessions: e.mgr, Events: e.mgr, Log: e.log,
		Queue:           koeQueue{e},
		Journal:         autoLog,
		HandAttention:   e.mgr.HandAttention,
		SettleAttention: e.mgr.SettleAttention,
		// While Koe is not available, what was routed to it goes to the
		// user.
		ReleaseKoeAttention: e.mgr.ReleaseKoeAttention,
		// The end of Koe's turn that took a question event hands it to
		// the user, unless Koe's answers to it are still being chosen.
		Turns: e.mgr,
		Typing: func(id, questionID string) bool {
			return e.koeSends != nil && e.koeSends.Typing(id, questionID)
		},
	}
	e.wake = autonomy.NewService(deps)

	koeAgent := e.koeAgent
	if st.hooks.koeAgent != nil {
		koeAgent = st.hooks.koeAgent
	}
	e.decisions = autonomy.NewDecisionService(autonomy.DecisionDeps{
		Store: store, Log: autoLog, Sessions: e.mgr, Publisher: e.mgr, Logger: e.log,
		PlanFate: e.planFate, PlanProject: e.planProject,
		TellKoe:   e.wake.TellKoe,
		Escalated: e.wake.KoeActed,
		KoeAgent:  koeAgent,
		// «Pause Koe» drops what Koe queued for other sessions.
		DiscardKoeSends: func() []autonomy.DiscardedSend {
			koe, ok := e.mgr.Orchestrator()
			if !ok {
				return nil
			}
			var out []autonomy.DiscardedSend
			for _, d := range e.messages.DiscardFrom(koe.ID) {
				out = append(out, autonomy.DiscardedSend{SessionID: d.Target, To: d.To, Text: d.Text})
			}
			return out
		},
	})
	// Koe becoming available hands it the answers and notes that wait.
	e.wake.WatchKoeAvailability(e.decisions.Kick)
	autonomy.RegisterDecisions(e.srv.Registry(), autonomy.DecisionRPCDeps{
		Service: e.decisions, Log: autoLog,
		// Each answer records the device that gave it, by the rule of the
		// prompts.
		Origin: e.disp.CallOrigin,
	})
	// The user gives a session to Koe or takes it from a client, and the
	// marks of what Koe's messages delivered.
	server.RegisterKoeFootprint(e.srv.Registry(), e.mgr, e.wake.SessionGiven)

	// Koe's sends: its step before the message service (send_message) and
	// its answers to question dialogs, which the sessions' question hook
	// checks for the log. No prompt hook: what Koe sends is the user's
	// word, with no note.
	e.koeSends = autonomy.NewKoeSendService(autonomy.KoeSendDeps{
		Store: store, Log: autoLog, Sessions: e.mgr,
		AnswerQuestion: e.mgr.AnswerQuestion,
		CanTakeInput:   e.mgr.CanTakeInput,
		Logger:         e.log,
		HandQuestion:   e.mgr.HandQuestion,
		PutFootprint:   e.mgr.PutKoeFootprint,
		Release:        e.mgr.ReleaseFromKoe,
		Acted:          e.wake.KoeActed,
	})
	e.mgr.ProvenanceHost().SetQuestionHook(e.koeSends.QuestionAnswered)
	// Koe's pause, the part of Koe's availability the session layer reads
	// from the autonomy store to route each attention event.
	e.mgr.SetKoePaused(e.wake.KoePaused)
	return nil
}

// koeQueue is Koe's way in for the autonomy services: the messages
// service's queue and the session's input gate.
type koeQueue struct{ e *engine }

func (q koeQueue) CanTakeInput(id string) bool { return q.e.mgr.CanTakeInput(id).OK() }

func (q koeQueue) Holds(id, topic string) bool {
	return q.e.messages.Holds(id, func(m messages.Entry) bool { return m.Topic == topic })
}

// Hand queues t for Koe as a digest (provenance.Digest): its chat item is a
// peer one.
func (q koeQueue) Hand(id string, t autonomy.KoeTell) error {
	r := q.e.messages.Post(messages.Entry{ID: t.ID, Target: id, Text: t.Text, Kind: messages.KindDigest,
		Origin: provenance.Digest(), Topic: t.Topic, Refs: t.Refs})
	switch {
	case r.Outcome != messages.Rejected:
		return nil
	case r.Reason == messages.ReasonNotSaved:
		return errors.New(r.Detail)
	}
	return errors.New("no Koe runs")
}

// Withdraw takes entry entryID out of Koe's queue while it is not being
// delivered (messages.Service.Withdraw): the question event merged into a
// new one.
func (q koeQueue) Withdraw(id, entryID string) bool {
	return q.withdraw(id, func(m messages.Entry) bool { return m.ID == entryID }) > 0
}

// WithdrawTopic takes every entry of topic not being delivered out of
// Koe's queue: the question events of an earlier run, at the wake
// service's start.
func (q koeQueue) WithdrawTopic(id, topic string) int {
	return q.withdraw(id, func(m messages.Entry) bool { return m.Topic == topic })
}

// withdraw is how many entries left Koe's queue: none when it could not be
// saved (the queue logs it), as they still go.
func (q koeQueue) withdraw(id string, match func(messages.Entry) bool) int {
	out, _ := q.e.messages.Withdraw(id, match)
	return len(out)
}

// koeAgent is Koe's agent as the catalogue describes it; ok false while
// there is no Koe.
func (e *engine) koeAgent() (autonomy.KoeAgent, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return e.mgr.KoeAgent(ctx)
}

// watchSessions hands every event of the session manager to onEvent, in
// order, until the engine stops (name is its step in the stop); onResync
// rebuilds from the current state what a watch cut off for being behind
// missed (session.Follow).
func (e *engine) watchSessions(st *starting, name string, onEvent func(session.Event), onResync func()) {
	unfollow := e.followSessions(st, name, onEvent, onResync)
	e.onStop(name, func(stopping) { unfollow() })
}

// followSessions is watchSessions without its step in the stop: unfollow
// ends the watch and returns once onEvent no longer runs. Events still
// queued then are not handed over.
func (e *engine) followSessions(st *starting, name string, onEvent func(session.Event), onResync func()) (unfollow func()) {
	var opts session.SubscribeOptions
	if st.hooks.watch != nil {
		onEvent = st.hooks.watch(name, &opts, onEvent)
	}
	ctx, cancel := context.WithCancel(context.Background())
	follow := session.Follow(ctx, e.mgr, opts, onEvent, onResync)
	done := make(chan struct{})
	go func() {
		defer close(done)
		follow()
	}()
	return func() {
		cancel()
		<-done
	}
}
