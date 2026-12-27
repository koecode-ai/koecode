// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"path/filepath"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// openMessages opens the one queue per session of what the engine sends
// a session on its own, before the services that queue into it (the plans'
// notices, Koe's wake and inbox): the service keeps its queues in
// <state dir>/messages/queue.json, delivers through the session's
// DeliverMessage when its input gate lets it (held while Koe is paused,
// holdMessage), one per turn, or, for a session's or Koe's message to a
// session that works, into its running turn through DeliverInTurn when its
// agent can take it there, after what the session's record holds for it
// (a pending clear and its handoff, Koe's handoff, a mode change's
// continuation), and reports the entries with no session sender
// (reportMessage). After each change of a queue it sets the session's
// queued_messages and publishes session.queue_changed. There is no engine guard on what Koe sends, which its
// agent's own auto mode judges.
func (e *engine) openMessages(*starting) error {
	svc, err := messages.New(messages.Config{
		WakeSession: e.mgr.Wake,
		Sessions:    e.mgr, Input: e.mgr, Events: e.mgr, Deliver: e.mgr.DeliverMessage, InTurn: e.mgr, Held: e.mgr, Publisher: e.mgr,
		Path: filepath.Join(e.dirs.State, messages.DirName, messages.FileName),
		Hold: e.holdMessage, Report: e.reportMessage, Settled: e.settledMessage, Count: func(id string, n int) { e.mgr.SetQueuedMessages(id, n) }, Log: e.log,
		// Koe's messages dropped when the user took their session go to
		// Koe's log (Koe hears of each from the queue's notice).
		Taken: func(target koewire.Session, dropped []messages.Discarded) {
			if e.koeSends == nil {
				return
			}
			texts := make([]string, len(dropped))
			for i, d := range dropped {
				texts[i] = d.Text
			}
			e.koeSends.TakenDiscarded(target.ID, target.Name, texts)
		},
	})
	if err != nil {
		return err
	}
	e.messages = svc
	// session.queue reads the queues' view.
	e.disp.SetQueueReader(svc.View)
	return nil
}

// holdMessage holds the head of target's queue while Koe is paused: a
// message of Koe's (it stays queued, and the pause's DiscardFrom drops
// and logs it), and a session's or a plan's message to Koe (it waits until
// Koe is resumed, whose bus news tries the queue again; it never expires),
// so a paused Koe does not act on its plans and gets them when resumed.
func (e *engine) holdMessage(target koewire.Session, m messages.Entry) bool {
	if !e.koeSends.KoePaused() {
		return false
	}
	toKoe := (m.Origin.Kind == provenance.KindSession || m.Origin.Kind == provenance.KindPlan) && session.IsKoe(target)
	return m.Origin.Kind == provenance.KindKoe || toKoe
}

// settledMessage hears a reported entry once the queue no longer holds
// it: a plan's message reported while the queue still held it (its report
// recomputes the blocks, reportMessage) has the blocks of its plans worked
// out again now, so a turn that ended before the report leaves its
// session blocked.
func (e *engine) settledMessage(r messages.Report) {
	if r.Entry.Origin.Kind == provenance.KindPlan {
		e.recomputePlanNeeds()
	}
}

// reportMessage hears what became of an entry with no session sender,
// routed by what it is: a question event
// not delivered hands its questions to the user; Koe's inbox answers are
// marked delivered, or go again; a plan's notice goes to the plans'
// notices, whose opportunity it opens until its turn ends or closes when
// dropped (what the plan still needs is read from its state).
func (e *engine) reportMessage(r messages.Report) {
	if r.Entry.Topic == autonomy.TopicEvent && e.wake != nil {
		// A question event that never reached Koe's agent: its questions
		// go to the user at once.
		e.wake.EventReported(r.Entry.ID, r.Delivered)
	}
	if r.Entry.Topic == autonomy.TopicAnswers {
		e.decisions.AnswersReported(r.Entry.Refs, r.MayHaveReached())
		return
	}
	if r.Entry.Origin.Kind == provenance.KindPlan {
		// Delivered, it is the session's opportunity until the turn that
		// took it ends; otherwise it closes it (the blocks are worked out
		// again).
		e.notices.Report(r.Entry.Target, r.Entry.ID, plans.NoticeReport{PlanID: r.Entry.Origin.PlanID,
			Text: r.Entry.Text, PlanIDs: r.Entry.Refs, Delivered: r.Delivered})
		if !r.Delivered {
			e.log.Warn("plan notice not delivered", "session", r.Entry.Target, "plan", r.Entry.Origin.PlanID,
				"message_id", r.Entry.ID, "why", r.Why)
		}
		return
	}
	if r.Delivered {
		return
	}
	e.log.Info("engine message not delivered", "session", r.Entry.Target, "kind", r.Entry.Kind,
		"message_id", r.Entry.ID, "why", r.Why)
}
