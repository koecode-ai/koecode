// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// MaxReplyOptions is how many options an alert may carry to be answered
// from the notification; a question or an escalation with more only opens.
const MaxReplyOptions = 4

// koeName is the title of Koe's alerts when Koe's session is not known.
const koeName = "Koe"

// PlanItem is one event of a plan that is the user's, as the plans' source
// gives it (Deps.Plans): the plan needs the user or has finished.
type PlanItem struct {
	PlanID    string
	ProjectID string
	// Title is the plan's name, the alert's title.
	Title string
	// Reason is plan_needs_you or plan_finished.
	Reason koewire.AlertReason
	// Key is the event's identity, stable for as long as it lasts and new
	// for each new appearance: the alert's id comes from it.
	Key   string
	Since time.Time
	Body  koewire.Text
}

// KoeMessage is a message Koe sent to tell the user something
// (inform_user), kept in alerts.json until the user writes to Koe.
type KoeMessage struct {
	ID   string    `json:"id"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Escalation is one of Koe's escalations as the rule reads it: the
// escalation, with its topic and its question, which KoeWire's Decision
// does not carry.
type Escalation struct {
	Decision koewire.Decision
	// Topic is autonomy.Decision.Topic: empty when Koe gave none.
	Topic string
	// Question is the title without the «topic: » that heads it
	// (autonomy.TitleWithoutTopic); read only with a topic.
	Question string
}

// Inputs is the state the rule reads: nothing else decides an alert.
type Inputs struct {
	// Sessions are the sessions' snapshots, Koe's among them.
	Sessions []koewire.Session
	// Plans are the plans' events (Deps.Plans).
	Plans []PlanItem
	// Decisions are the escalations; only the open ones Koe opened count.
	Decisions []Escalation
	// KoeMessages are Koe's messages in force.
	KoeMessages []KoeMessage
}

// Events are the user's events in st: every alert the engine could raise
// now, before the switches. Sessions follow their attention (AttentionOf)
// and route (attention_route, which already weighs Koe's footprint and
// whether Koe can take it): what goes to Koe is not the user's, and Koe's
// own turn's end is nobody's. Every plan event, every open escalation and
// every message of Koe's is the user's. The order is stable: by family,
// then since, then id.
func Events(st Inputs) []koewire.Alert {
	var out []koewire.Alert
	koeID, koeTitle := "", koeName
	for _, s := range st.Sessions {
		if session.IsKoe(s) {
			koeID = s.ID
			if s.Name != "" {
				koeTitle = s.Name
			}
		}
		if a, ok := sessionEvent(s); ok {
			out = append(out, a)
		}
	}
	for _, p := range st.Plans {
		out = append(out, planEvent(p))
	}
	for _, d := range st.Decisions {
		if a, ok := escalationEvent(d, koeTitle); ok {
			out = append(out, a)
		}
	}
	for _, m := range st.KoeMessages {
		out = append(out, koeMessageEvent(m, koeID, koeTitle))
	}
	slices.SortFunc(out, func(a, b koewire.Alert) int {
		return cmp.Or(cmp.Compare(familyRank(a.Family), familyRank(b.Family)),
			cmp.Compare(a.Since, b.Since), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func familyRank(f koewire.AlertFamily) int {
	switch f {
	case koewire.AlertFamilyEscalation:
		return 0
	case koewire.AlertFamilyNeedsYou:
		return 1
	}
	return 2
}

// sessionEvent is session s's event for the user, if it has one.
func sessionEvent(s koewire.Session) (koewire.Alert, bool) {
	att := session.AttentionOf(s)
	if att.Kind == session.AttentionNone {
		return koewire.Alert{}, false
	}
	// Without a route the event is the user's; a permission always is.
	if att.Kind != session.AttentionPermission && s.AttentionRoute != nil && *s.AttentionRoute == koewire.QuestionRouteKoe {
		return koewire.Alert{}, false
	}
	if att.Kind == session.AttentionTurnEnded && session.IsKoe(s) {
		return koewire.Alert{}, false
	}
	a := koewire.Alert{
		Title:     Title(s.Name),
		Since:     msOf(att.Since),
		SessionID: koewire.OptString(s.ID),
		ProjectID: s.ProjectID,
	}
	pp := s.PendingPermission
	switch att.Kind {
	case session.AttentionPermission:
		a.Family, a.Reason = koewire.AlertFamilyNeedsYou, koewire.AlertReasonPermission
		detail := ""
		if pp != nil {
			detail = strings.TrimSpace(pp.Tool + " " + pp.Message.Text)
		}
		a.Body = PermissionBody(detail)
		if pp != nil {
			a.ID = ID("permission", s.ID, pp.RequestID)
			a.Reply = &koewire.AlertReply{Kind: koewire.AlertReplyKindPermission, RequestID: koewire.OptString(pp.RequestID)}
		} else {
			// A peer message held for the user's approval in the terminal:
			// it only opens.
			a.ID = ID("permission", s.ID, "since", strconv.FormatInt(a.Since, 10))
		}
	case session.AttentionQuestion:
		a.Family, a.Reason = koewire.AlertFamilyNeedsYou, koewire.AlertReasonQuestion
		var q *koewire.Question
		requestID, note := "", ""
		if pp != nil {
			q, requestID, note = pp.Question, pp.RequestID, deref(pp.KoeNote)
		}
		text := ""
		if q != nil && len(q.Questions) > 0 {
			text = q.Questions[0].Question
		}
		a.Body = QuestionBody(text, note)
		if requestID != "" {
			a.ID = ID("question", s.ID, requestID)
		} else {
			a.ID = ID("question", s.ID, "since", strconv.FormatInt(a.Since, 10))
		}
		if requestID != "" && q != nil && len(q.Questions) == 1 {
			if opts := q.Questions[0].Options; len(opts) >= 1 && len(opts) <= MaxReplyOptions {
				r := &koewire.AlertReply{Kind: koewire.AlertReplyKindQuestion, RequestID: koewire.OptString(requestID)}
				for _, o := range opts {
					r.Options = append(r.Options, koewire.AlertReplyOption{Label: o.Label})
				}
				a.Reply = r
			}
		}
	case session.AttentionBlocked:
		a.Family, a.Reason = koewire.AlertFamilyNeedsYou, koewire.AlertReasonBlocked
		var reason *koewire.SessionBlockReason
		since := a.Since
		if w := att.Wait; w != nil {
			if w.Reason != nil {
				r := *w.Reason
				reason = &r
			}
			if w.Since != nil {
				since = *w.Since
			}
		}
		a.BlockReason, a.Since = reason, since
		a.Body = BlockedBody(reason)
		why := ""
		if reason != nil {
			why = string(*reason)
		}
		a.ID = ID("blocked", s.ID, why, strconv.FormatInt(since, 10))
	case session.AttentionTurnEnded:
		a.Family, a.Reason = koewire.AlertFamilyInformsYou, koewire.AlertReasonTurnEnded
		a.Body = TurnEndedBody()
		a.ID = ID("turn_ended", s.ID, strconv.FormatInt(a.Since, 10))
	}
	return a, true
}

// A finished plan informs. Other plan alerts need the user.
func planFamily(r koewire.AlertReason) koewire.AlertFamily {
	if r == koewire.AlertReasonPlanFinished {
		return koewire.AlertFamilyInformsYou
	}
	return koewire.AlertFamilyNeedsYou
}

func planEvent(p PlanItem) koewire.Alert {
	return koewire.Alert{
		ID:        ID("plan", p.PlanID, p.Key),
		Family:    planFamily(p.Reason),
		Reason:    p.Reason,
		Title:     Title(p.Title),
		Body:      p.Body,
		Since:     msOf(p.Since),
		PlanID:    koewire.OptString(p.PlanID),
		ProjectID: koewire.OptString(p.ProjectID),
	}
}

// escalationEvent is escalation e's alert while it is open. This is the one
// place that words an escalation for every app and notification: its topic
// is the title (Koe's name when it has none), and the body says what kind it
// is («Decide:», «Your turn:») with the question or the action, without the
// topic that heads the title kept.
func escalationEvent(e Escalation, koeTitle string) (koewire.Alert, bool) {
	d := e.Decision
	if d.Status != koewire.DecisionStatusOpen {
		return koewire.Alert{}, false
	}
	action := d.Kind == koewire.DecisionKindAction
	title, question := koeTitle, d.Title
	if e.Topic != "" && e.Question != "" {
		title, question = e.Topic, e.Question
	}
	a := koewire.Alert{
		ID:         ID("escalation", d.ID),
		Family:     koewire.AlertFamilyEscalation,
		Reason:     koewire.AlertReasonEscalation,
		Title:      Title(title),
		Body:       EscalationBody(question, action),
		Since:      d.CreatedAt,
		DecisionID: koewire.OptString(d.ID),
		ProjectID:  d.ProjectID,
	}
	if c := d.Cause; c != nil {
		a.SessionID, a.PlanID = c.SessionID, c.PlanID
	}
	switch {
	case action:
		a.Reply = &koewire.AlertReply{Kind: koewire.AlertReplyKindAction}
	case len(d.Options) >= 1 && len(d.Options) <= MaxReplyOptions:
		r := &koewire.AlertReply{Kind: koewire.AlertReplyKindDecision}
		for _, o := range d.Options {
			r.Options = append(r.Options, koewire.AlertReplyOption{Label: o.Label, ID: o.ID})
		}
		a.Reply = r
	}
	return a, true
}

// koeMessageEvent is the alert of Koe's message m: it opens Koe's chat.
func koeMessageEvent(m KoeMessage, koeID, koeTitle string) koewire.Alert {
	return koewire.Alert{
		ID:        ID("koe_message", m.ID),
		Family:    koewire.AlertFamilyInformsYou,
		Reason:    koewire.AlertReasonKoeMessage,
		Title:     Title(koeTitle),
		Body:      KoeMessageBody(m.Text),
		Since:     msOf(m.At),
		SessionID: koewire.OptString(koeID),
	}
}

// ID is the alert id of the event whose identity is parts: the first 16
// bytes of the SHA-256 of the parts, unpadded base64url, like a random
// alert id. The same event always gives the same id, across reconnections
// and restarts; a new appearance has another identity, so another id.
func ID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return base64.RawURLEncoding.EncodeToString(h[:16])
}

func msOf(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
