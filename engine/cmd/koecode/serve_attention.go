// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/domain/alerts"
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's alerts: one service decides every alert to
// the user, and one follower of the bus tells it when what it reads
// changed. On every change of a session, a plan or an escalation the
// follower first closes the escalations whose cause went away, then
// reconciles the alerts, so an alert is withdrawn in the same handling as
// the change that ends it. Nothing runs by time.

// buildAlerts opens alerts.json and makes the alerts service on the
// sessions, the plans' source, the escalations and the push relay, and
// registers its methods (alert.list, waiting.list, alert.settings,
// alert.update_settings). It publishes nothing until every source says it
// is loaded (watchAttention).
func (e *engine) buildAlerts() error {
	store, recovered, err := alerts.OpenStore(filepath.Join(e.dirs.State, alerts.FileName))
	if err != nil {
		return err
	}
	if recovered != "" {
		e.log.Warn("alerts: alerts.json was unreadable and starts again with the default switches", "moved_to", recovered)
	}
	e.alerts = alerts.NewService(alerts.Deps{
		Store:     store,
		Sessions:  e.mgr.Sessions,
		Plans:     e.plansForAlerts,
		Decisions: e.openEscalations,
		Publisher: e.mgr,
		Relay:     e.relay,
		Logger:    e.log,
	})
	alerts.Register(e.srv.Registry(), e.alerts)
	e.srv.SetAlertSettings(e.alerts.Settings)
	return nil
}

// watchAttention starts the one follower of the bus for the alerts and
// tells the service every source is loaded, which runs the first
// reconciliation. It is registered last in the start, so it stops first,
// before the drain: the sessions a shutdown stops do not withdraw the
// alerts still open when the engine is back.
func (e *engine) watchAttention(st *starting) {
	e.watchSessions(st, "alerts", e.attentionChanged, e.attentionResync)
	// The blocks by the plans, worked out once everything they read is
	// loaded (the plans with their owners swept, the sessions, the queues,
	// the escalations), before the alerts' first reconciliation reads them;
	// then on every turn that ends with a plan's message and every change
	// of Koe's availability.
	e.runs.StartNeeds()
	cancelTurns := e.mgr.WatchTurns(func(t session.TurnEnded) {
		go e.notices.TurnEnded(t.SessionID, t.Carried())
	})
	e.onStop("plan-turns", func(stopping) { cancelTurns() })
	e.wake.WatchKoeAvailability(func() { go e.recomputePlanNeeds() })
	for _, src := range alerts.Sources {
		e.alerts.MarkLoaded(src)
	}
}

// attentionChanged handles one event of the bus: a change of a session, a
// plan or an escalation works out again the blocks by the plans, closes
// the escalations that lost their cause and reconciles the alerts.
func (e *engine) attentionChanged(ev session.Event) {
	if patch, ok := ev.Frame.(*koewire.SessionPatch); ok {
		e.userWroteToKoe(patch.SessionID)
	}
	switch ev.Frame.(type) {
	case *koewire.SessionQueueChanged:
		// A plan notice can start or stop waiting for the editor without
		// any change to the plan or the recipient's availability.
		e.alerts.Reconcile()
	case *koewire.SessionUpsert, *koewire.SessionPatch, *koewire.SessionRemoved,
		*koewire.PlanUpsert, *koewire.PlanRemoved,
		*koewire.DecisionUpsert, *koewire.DecisionRemoved:
		e.attentionResync()
	}
}

// userWroteToKoe withdraws Koe's informative messages (inform_user) once
// the user writes to Koe: a change of Koe's session whose current turn a
// prompt of the user's opened (a device's or a local one, the footprint's
// rule) drops the messages Koe sent before that turn. A message from the
// engine to Koe ([KoeCode], a digest) is not the user's and drops nothing.
func (e *engine) userWroteToKoe(sessionID string) {
	if !e.mgr.IsOrchestrator(sessionID) {
		return
	}
	o, ok := e.mgr.TurnOpening(sessionID)
	if !ok || !session.FootprintUserOrigin(o.Origin) {
		return
	}
	if err := e.alerts.ClearKoeMessagesBefore(o.At); err != nil {
		e.log.Warn("alerts: Koe's messages not withdrawn", "err", err)
	}
}

// attentionResync is the same from the current state: what a watch cut
// off for being behind missed. The blocks by the plans come first: their
// session.patch comes back to this follower, and the alerts read them.
func (e *engine) attentionResync() {
	e.recomputePlanNeeds()
	if e.decisions != nil {
		e.decisions.CloseLostCauses()
	}
	e.alerts.Reconcile()
}

// openEscalations are the open escalations, as the alerts read them.
func (e *engine) openEscalations() []alerts.Escalation {
	if e.decisions == nil {
		return nil
	}
	open := e.decisions.Open()
	out := make([]alerts.Escalation, 0, len(open))
	for _, d := range open {
		out = append(out, alerts.Escalation{Decision: autonomy.DecisionToKoeWire(d), Topic: d.Topic, Question: autonomy.TitleWithoutTopic(d.Topic, d.Title)})
	}
	return out
}

// plansForAlerts is the plans' source of the alerts (alerts.Deps.Plans):
// what the plans have for the user (RunService.UserItems), derived from
// their state. This includes news the recipient cannot take yet.
func (e *engine) plansForAlerts() []alerts.PlanItem {
	if e.runs == nil {
		return nil
	}
	items := e.runs.UserItems()
	out := make([]alerts.PlanItem, 0, len(items))
	for _, it := range items {
		out = append(out, planItem(it))
	}
	return out
}

// planItem is the alert of one of the plans' items for the user: its
// reason, its body and, from the view (plans.NeedsOf), the key that lasts
// as long as the item does and its start, both read from what is saved,
// so a restart keeps the alert's id and a new appearance changes it.
func planItem(it plans.UserItem) alerts.PlanItem {
	p := &it.Plan.Plan
	out := alerts.PlanItem{PlanID: p.ID, ProjectID: p.ProjectID, Title: p.Title}
	if in := it.Info; in != nil {
		out.Key, out.Since = alerts.ID(in.Key...), time.UnixMilli(in.Since)
		out.Reason, out.Body = koewire.AlertReasonPlanFinished, alerts.PlanFinishedBody()
		return out
	}
	n := it.Need
	out.Reason, out.Key, out.Since = koewire.AlertReasonPlanNeedsYou, alerts.ID(n.Key...), time.UnixMilli(n.Since)
	out.Body = needBody(p, n)
	return out
}

// needBody is the body of the alert of need n of plan p.
func needBody(p *koewire.Plan, n *plans.Need) koewire.Text {
	switch n.Kind {
	case plans.NeedAgentHeld:
		reason := koewire.Text{}
		if p.Run != nil {
			for _, h := range p.Run.Holds {
				if h.Agent == n.Agent {
					reason = h.Text
				}
			}
		}
		return alerts.PlanAgentHeldBody(n.Agent, reason)
	case plans.NeedDiskPaused:
		var free, minFree int
		var need *int64
		if p.Run != nil && p.Run.Disk != nil {
			d := p.Run.Disk
			free, minFree, need = gigabytesDown(d.FreeBytes), gigabytesDown(d.MinFreeBytes), d.NeedBytes
		}
		return alerts.PlanDiskPausedBody(free, gigabytesUp(need), minFree)
	case plans.NeedStepStopped:
		for i := range p.Steps {
			if s := &p.Steps[i]; s.ID == n.WorkStepID && s.Stop != nil {
				return alerts.PlanStepStoppedBody(int(s.Number), s.Title, s.Stop.Text)
			}
		}
		return alerts.PlanStepStoppedBody(0, "", koewire.Text{})
	}
	return koewire.Text{}
}

// gigabytesDown and gigabytesUp are a byte count in whole GB (10^9),
// rounded down (what is free) or up (what a build needs).
func gigabytesDown(n int64) int { return int(n / 1_000_000_000) }

func gigabytesUp(n *int64) int {
	if n == nil {
		return 0
	}
	return int((*n + 999_999_999) / 1_000_000_000)
}
