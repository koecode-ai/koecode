// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/provenance"
)

// The decision inbox: a question Koe needs the user to settle, or something
// only the user can do. Plain types with the clock passed in; the service on
// top keeps them on disk and feeds them the facts.

// DecisionKind is what an inbox item asks for.
type DecisionKind string

const (
	// DecisionChoice: choose among options (or answer in free text).
	DecisionChoice DecisionKind = "decision"
	// DecisionAction: something only the user can do (sign, approve, send).
	DecisionAction DecisionKind = "action"
)

// DecisionUrgency tells how much an item holds things up.
type DecisionUrgency string

const (
	UrgencyNormal DecisionUrgency = "normal"
	// UrgencyBlocking: something is stopped until the user answers.
	UrgencyBlocking DecisionUrgency = "blocking"
)

// DecisionStatus is where an item is in its life.
type DecisionStatus string

const (
	StatusOpen     DecisionStatus = "open"
	StatusAnswered DecisionStatus = "answered"
	// StatusResolved: closed because its cause went away (Cause).
	StatusResolved DecisionStatus = "resolved"
	// StatusWithdrawn: Koe no longer needs it.
	StatusWithdrawn DecisionStatus = "withdrawn"
)

// DecisionOption is one option of a decision.
type DecisionOption struct {
	// ID is the stable id of an option the engine words (OptionApproveSeries,
	// OptionNotYet), which the clients label in their language; "" for an
	// option Koe wrote.
	ID string `json:"id,omitempty"`
	// Label is Koe's text, or the English fallback of an option with an ID.
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// The ids of the options the engine words (DecisionOption.ID).
const (
	// OptionApproveSeries approves a series of plans (option 0 of a
	// decision with Series).
	OptionApproveSeries = "approve_series"
	// OptionNotYet turns the series down for now.
	OptionNotYet = "not_yet"
)

// SeriesOptions are the options of a decision on a series of plans:
// approval first, by id, with their English labels as the fallback.
func SeriesOptions() []DecisionOption {
	return []DecisionOption{
		{ID: OptionApproveSeries, Label: "Approve the series"},
		{ID: OptionNotYet, Label: "Not yet"},
	}
}

// DecisionAnswer is the user's answer.
type DecisionAnswer struct {
	// OptionIndex is the chosen option, nil for free text only.
	OptionIndex *int      `json:"option_index,omitempty"`
	Text        string    `json:"text,omitempty"`
	At          time.Time `json:"at"`
	// Device is where the user answered: the device's name, or "Koe" (told
	// to Koe by voice or typing).
	Device string `json:"device"`
	// DeviceID is the answering device's id, by the engine's own record of
	// the answering connection (never by Device); empty for a local client,
	// Koe or an answer saved before the engine recorded it. An "origin"
	// that older decisions.json files keep is ignored on load.
	DeviceID string `json:"device_id,omitempty"`
}

// RequestKind is the kind of a session's request an escalation is tied
// to (DecisionCause.Request).
type RequestKind string

const (
	RequestPermission RequestKind = "permission"
	RequestQuestion   RequestKind = "question"
)

// DecisionCause is what an escalation is about, and what closes it by
// itself when it goes away (AutoResolver): the session's open request of
// its kind, the session's block, the session, the plan.
// Every part is optional; a cause with none never closes by itself.
type DecisionCause struct {
	// SessionID is the session it is about: deleting it closes the item.
	SessionID string `json:"session_id,omitempty"`
	// Request ties it to the session's open request of that kind: the
	// item closes when that request is no longer open.
	Request RequestKind `json:"request,omitempty"`
	// RequestID is the id of the request it is bound to, bound when it is
	// posted (DecisionService.Post): nil for an item saved by an older
	// engine or imported, "" when no request of its kind was open.
	RequestID *string `json:"request_id,omitempty"`
	// PlanID is the plan it is about: the plan's end (integrated, aborted,
	// archived, deleted) closes the item.
	PlanID string `json:"plan_id,omitempty"`
	// Block ties it to the session's block of that key (the block's
	// attention event, blocked:<reason>:<since>; session.OpenRequests.Block):
	// the item closes when the session no longer shows that block. It is
	// bound when an item about a session, not about one of its requests,
	// is posted while the session is blocked (BindCause).
	Block string `json:"block,omitempty"`
}

// IsZero reports whether the cause names nothing.
func (c DecisionCause) IsZero() bool {
	return c.SessionID == "" && c.Request == "" && c.RequestID == nil && c.PlanID == "" &&
		c.Block == ""
}

// waitsForRequest reports whether the item closes on a session's request.
func (c DecisionCause) waitsForRequest() bool { return c.SessionID != "" && c.Request != "" }

func (c DecisionCause) clone() DecisionCause {
	if c.RequestID != nil {
		c.RequestID = new(*c.RequestID)
	}
	return c
}

// LegacyCause is the cause of an item saved before causes existed, from
// its session_id and resolves_when (event permissionAnswered,
// questionAnswered or planMerged, its target and its bound request).
func LegacyCause(sessionID, event, target string, request *string) DecisionCause {
	c := DecisionCause{SessionID: strings.TrimSpace(sessionID)}
	target = strings.TrimSpace(target)
	switch event {
	case "permissionAnswered", "questionAnswered":
		c.SessionID, c.Request = target, RequestQuestion
		if event == "permissionAnswered" {
			c.Request = RequestPermission
		}
		if request != nil {
			c.RequestID = new(*request)
		}
	case "planMerged":
		c.PlanID = target
	}
	return c
}

// Decision is one item of the inbox.
type Decision struct {
	ID   string       `json:"id"`
	Kind DecisionKind `json:"kind"`
	// Topic is what it is about, in a few words: the title of its alert.
	// Empty in one posted without it and in one saved before topics.
	Topic string `json:"topic,omitempty"`
	// Title is the question or the action, kept whole: with a topic it
	// starts with «topic: » (TitleWithTopic).
	Title   string           `json:"title"`
	Context string           `json:"context"`
	Options []DecisionOption `json:"options,omitempty"`
	// Recommendation is the index of Koe's pick in Options.
	Recommendation       *int   `json:"recommendation,omitempty"`
	RecommendationReason string `json:"recommendation_reason,omitempty"`
	ProjectID            string `json:"project_id,omitempty"`
	// Cause is what it is about and what closes it by itself.
	Cause   DecisionCause   `json:"cause,omitzero"`
	Urgency DecisionUrgency `json:"urgency"`
	Status  DecisionStatus  `json:"status"`
	Answer  *DecisionAnswer `json:"answer,omitempty"`
	// ClosedReason is why it closed without an answer: Koe's reason to
	// withdraw it, or the event.
	ClosedReason string     `json:"closed_reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
	// DeliveredAt: the answer was typed into Koe.
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
	// Series are the plans, in order, Koe may start one after another once
	// the user approves them (option 0); see start_next_in_series.
	Series []string `json:"series,omitempty"`
	// ClosedBy is who closed it (nil while open, and for items closed
	// before it was recorded).
	ClosedBy *DecisionCloser `json:"closed_by,omitempty"`
}

// UnmarshalJSON reads an item, also one saved before causes existed: its
// session_id and resolves_when become its cause (LegacyCause).
func (d *Decision) UnmarshalJSON(data []byte) error {
	type plain Decision
	var aux struct {
		plain
		SessionID    string `json:"session_id"`
		ResolvesWhen *struct {
			Event   string  `json:"event"`
			Target  string  `json:"target"`
			Request *string `json:"request_id"`
		} `json:"resolves_when"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*d = Decision(aux.plain)
	if d.Cause.IsZero() && (aux.SessionID != "" || aux.ResolvesWhen != nil) {
		event, target, request := "", "", (*string)(nil)
		if rw := aux.ResolvesWhen; rw != nil {
			event, target, request = rw.Event, rw.Target, rw.Request
		}
		d.Cause = LegacyCause(aux.SessionID, event, target, request)
	}
	return nil
}

// CloserKind is who closed an item.
type CloserKind string

const (
	CloserUser    CloserKind = "user"
	CloserKoe     CloserKind = "koe"
	CloserSession CloserKind = "session"
	CloserEvent   CloserKind = "event"
)

// DecisionCloser is who closed an item: the user on a device, Koe, a
// session by its name, or the event it waited for.
type DecisionCloser struct {
	Kind CloserKind `json:"kind"`
	// Name is the user's device or the session's name.
	Name string `json:"name,omitempty"`
}

// closerOfDevice is who answered on device: Koe, or the user there.
func closerOfDevice(device string) *DecisionCloser {
	if device == "Koe" {
		return &DecisionCloser{Kind: CloserKoe}
	}
	return &DecisionCloser{Kind: CloserUser, Name: device}
}

// IsOpen reports whether the item still waits for the user.
func (d Decision) IsOpen() bool { return d.Status == StatusOpen }

// AnswerSummary is the answer in words: the option's label, the user's
// text, or both; "" without an answer.
func (d Decision) AnswerSummary() string {
	if d.Answer == nil {
		return ""
	}
	option := ""
	if i := d.Answer.OptionIndex; i != nil && *i >= 0 && *i < len(d.Options) {
		option = d.Options[*i].Label
	}
	text := strings.TrimSpace(d.Answer.Text)
	switch {
	case option != "" && text != "":
		return option + " — " + text
	case option != "":
		return option
	default:
		return text
	}
}

// clone is a deep copy, so callers never share slices with the book.
func (d Decision) clone() Decision {
	d.Options = slices.Clone(d.Options)
	d.Series = slices.Clone(d.Series)
	if d.Answer != nil {
		a := *d.Answer
		if a.OptionIndex != nil {
			i := *a.OptionIndex
			a.OptionIndex = &i
		}
		d.Answer = &a
	}
	d.Cause = d.Cause.clone()
	if d.Recommendation != nil {
		r := *d.Recommendation
		d.Recommendation = &r
	}
	if d.ClosedBy != nil {
		c := *d.ClosedBy
		d.ClosedBy = &c
	}
	return d
}

// The book's limits (DecisionBook).
const (
	MaxDecisionTopic   = 40
	MaxDecisionTitle   = 200
	MaxDecisionContext = 600
	MinDecisionOptions = 2
	MaxDecisionOptions = 5
	// KeepClosedDecisions: answered and closed items stay this long, for
	// the log and list_decisions.
	KeepClosedDecisions = 30 * 24 * time.Hour
)

// DecisionError is a refusal of the book, in English for Koe.
type DecisionError struct{ Message string }

func (e *DecisionError) Error() string { return e.Message }

func decisionErr(format string, args ...any) error {
	return &DecisionError{Message: fmt.Sprintf(format, args...)}
}

// DecisionBook holds the inbox's items and its rules: what Koe may post,
// deduplication, answers, closing and how long closed items stay. It is a value; the caller serializes access.
type DecisionBook struct {
	Items []Decision `json:"items"`
}

// Post opens draft, or updates the open item with the same kind, question
// and origin (Koe asking again after a wake, sameItem). isNew tells
// whether to alert. draft's ID, Status and CreatedAt must be set by the
// caller; topic, title and context are trimmed, and a topic heads the
// title kept (TitleWithTopic), which the limits check. An update with a
// topic takes it, and its title unless only the case differs.
func (b *DecisionBook) Post(draft Decision) (Decision, bool, error) {
	draft = draft.clone()
	draft.Topic = strings.TrimSpace(draft.Topic)
	draft.Title = strings.TrimSpace(draft.Title)
	draft.Context = strings.TrimSpace(draft.Context)
	if draft.Urgency == "" {
		draft.Urgency = UrgencyNormal
	}
	if draft.Status == "" {
		draft.Status = StatusOpen
	}
	draft.Title = TitleWithTopic(draft.Topic, draft.Title)
	if err := ValidateDecision(draft); err != nil {
		return Decision{}, false, err
	}
	for i, it := range b.Items {
		if !it.IsOpen() || !sameItem(it, draft) {
			continue
		}
		if draft.Topic != "" {
			it.Topic = draft.Topic
			if !strings.EqualFold(it.Title, draft.Title) {
				it.Title = draft.Title
			}
		}
		it.Context = draft.Context
		it.Options = draft.Options
		it.Recommendation = draft.Recommendation
		it.RecommendationReason = draft.RecommendationReason
		if !draft.Cause.IsZero() {
			it.Cause = draft.Cause
		}
		it.Urgency = draft.Urgency
		it.Series = draft.Series
		b.Items[i] = it
		return it.clone(), false, nil
	}
	b.Items = append(b.Items, draft)
	return draft.clone(), true, nil
}

// Bind binds the open item id, which waits for a session's request, to
// request; it reports whether the item changed.
func (b *DecisionBook) Bind(id, request string) bool {
	for i, it := range b.Items {
		if !strings.EqualFold(it.ID, id) || !it.IsOpen() || !it.Cause.waitsForRequest() {
			continue
		}
		if r := it.Cause.RequestID; r != nil && *r == request {
			return false
		}
		b.Items[i].Cause.RequestID = &request
		return true
	}
	return false
}

// ValidateDecision checks an item against the book's limits.
func ValidateDecision(d Decision) error {
	if d.Title == "" {
		return decisionErr("title is empty")
	}
	if utf8.RuneCountInString(d.Topic) > MaxDecisionTopic {
		return decisionErr("topic is longer than %d characters: give it in a few words", MaxDecisionTopic)
	}
	if utf8.RuneCountInString(d.Title) > MaxDecisionTitle {
		if d.Topic != "" {
			return decisionErr("title, headed by its topic, is longer than %d characters", MaxDecisionTitle)
		}
		return decisionErr("title is longer than %d characters", MaxDecisionTitle)
	}
	if utf8.RuneCountInString(d.Context) > MaxDecisionContext {
		return decisionErr("context is longer than %d characters: keep it short, the user reads it on a phone", MaxDecisionContext)
	}
	switch d.Kind {
	case DecisionChoice:
		if n := len(d.Options); n < MinDecisionOptions || n > MaxDecisionOptions {
			return decisionErr("a decision needs %d to %d options", MinDecisionOptions, MaxDecisionOptions)
		}
		for _, o := range d.Options {
			if strings.TrimSpace(o.Label) == "" {
				return decisionErr("every option needs a label")
			}
		}
		if r := d.Recommendation; r != nil && (*r < 0 || *r >= len(d.Options)) {
			return decisionErr("recommendation must be the index of an option (0-%d)", len(d.Options)-1)
		}
	case DecisionAction:
		if len(d.Options) > 0 {
			return decisionErr("a user action has no options")
		}
	default:
		return decisionErr("unknown kind %q", d.Kind)
	}
	return nil
}

// topicSeparator joins an escalation's topic to its question in the title
// kept. It is no word, so it serves every language.
const topicSeparator = ": "

// TitleWithTopic is the title an escalation keeps: title headed by
// «topic: », so that it reads whole without its alert (its detail, the log,
// list_decisions, the answer Koe gets). A title that already starts with it
// (case aside) and a title with no topic stay as they are.
func TitleWithTopic(topic, title string) string {
	if topic == "" {
		return title
	}
	if _, ok := cutTopic(topic, title); ok {
		return title
	}
	return topic + topicSeparator + title
}

// TitleWithoutTopic is title without the «topic: » that heads it: what its
// alert says under the topic. A title that does not start with it, or that
// is nothing else, stays whole.
func TitleWithoutTopic(topic, title string) string {
	if rest, ok := cutTopic(topic, title); ok && rest != "" {
		return rest
	}
	return title
}

func cutTopic(topic, title string) (string, bool) {
	head := topic + topicSeparator
	if topic == "" || len(title) < len(head) || !strings.EqualFold(title[:len(head)], head) {
		return title, false
	}
	return strings.TrimSpace(title[len(head):]), true
}

// sameItem tells whether b asks again what a asks: the same kind, origin
// and title, or the same question (case aside) where one of them has no
// topic, so that one kept without a topic is not posted twice once its
// topic comes. Two different topics are two matters, even with the same
// question («2.3: ¿La publico?», «2.4: ¿La publico?»): neither hides the other.
func sameItem(a, b Decision) bool {
	if a.Kind != b.Kind || !strings.EqualFold(a.Cause.SessionID, b.Cause.SessionID) ||
		!strings.EqualFold(a.ProjectID, b.ProjectID) {
		return false
	}
	if strings.EqualFold(a.Title, b.Title) {
		return true
	}
	if a.Topic != "" && b.Topic != "" && !strings.EqualFold(a.Topic, b.Topic) {
		return false
	}
	return strings.EqualFold(TitleWithoutTopic(a.Topic, a.Title), TitleWithoutTopic(b.Topic, b.Title))
}

func (b *DecisionBook) index(id string) int {
	return slices.IndexFunc(b.Items, func(d Decision) bool { return strings.EqualFold(d.ID, id) })
}

// Answer records the user's answer (a tap, text, voice); an action is
// answered by "Hecho" (no option, maybe text).
func (b *DecisionBook) Answer(id string, ans DecisionAnswer) (Decision, error) {
	i := b.index(id)
	if i < 0 {
		return Decision{}, decisionErr("no decision %s", id)
	}
	it := b.Items[i]
	if !it.IsOpen() {
		return Decision{}, decisionErr("decision «%s» is already %s", it.Title, it.Status)
	}
	if o := ans.OptionIndex; o != nil && (*o < 0 || *o >= len(it.Options)) {
		return Decision{}, decisionErr("no option %d in «%s»", *o, it.Title)
	}
	if it.Kind == DecisionChoice && ans.OptionIndex == nil && strings.TrimSpace(ans.Text) == "" {
		return Decision{}, decisionErr("an answer needs an option or some text")
	}
	if ans.OptionIndex != nil {
		o := *ans.OptionIndex
		ans.OptionIndex = &o
	}
	at := ans.At
	it.Status = StatusAnswered
	it.Answer = &ans
	it.ClosedAt = &at
	it.ClosedBy = closerOfDevice(ans.Device)
	b.Items[i] = it
	return it.clone(), nil
}

// Withdraw closes an open item Koe no longer needs.
func (b *DecisionBook) Withdraw(id, reason string, now time.Time) (Decision, error) {
	return b.close(id, StatusWithdrawn, reason, DecisionCloser{Kind: CloserKoe}, now)
}

// Resolve closes an open item because the event it waited for happened.
func (b *DecisionBook) Resolve(id, reason string, now time.Time) (Decision, error) {
	return b.close(id, StatusResolved, reason, DecisionCloser{Kind: CloserEvent}, now)
}

// Settle closes an open item whose reason went, settled by by.
func (b *DecisionBook) Settle(id, reason string, by DecisionCloser, now time.Time) (Decision, error) {
	return b.close(id, StatusResolved, reason, by, now)
}

func (b *DecisionBook) close(id string, status DecisionStatus, reason string, by DecisionCloser, now time.Time) (Decision, error) {
	i := b.index(id)
	if i < 0 {
		return Decision{}, decisionErr("no decision %s", id)
	}
	it := b.Items[i]
	if !it.IsOpen() {
		return Decision{}, decisionErr("decision «%s» is already %s", it.Title, it.Status)
	}
	it.Status = status
	it.ClosedReason = reason
	it.ClosedAt = &now
	it.ClosedBy = &by
	b.Items[i] = it
	return it.clone(), nil
}

// Undelivered are the answers not yet typed into Koe, oldest first.
func (b *DecisionBook) Undelivered() []Decision {
	var out []Decision
	for _, it := range b.Items {
		if it.Status == StatusAnswered && it.DeliveredAt == nil {
			out = append(out, it.clone())
		}
	}
	slices.SortStableFunc(out, func(x, y Decision) int { return closedOrCreated(x).Compare(closedOrCreated(y)) })
	return out
}

func closedOrCreated(d Decision) time.Time {
	if d.ClosedAt != nil {
		return *d.ClosedAt
	}
	return d.CreatedAt
}

// MarkDelivered records that the answers of ids were typed into Koe.
func (b *DecisionBook) MarkDelivered(ids []string, now time.Time) {
	for i := range b.Items {
		if slices.ContainsFunc(ids, func(id string) bool { return strings.EqualFold(id, b.Items[i].ID) }) {
			t := now
			b.Items[i].DeliveredAt = &t
		}
	}
}

// Item is the item id, if the book has it.
func (b *DecisionBook) Item(id string) (Decision, bool) {
	if i := b.index(id); i >= 0 {
		return b.Items[i].clone(), true
	}
	return Decision{}, false
}

// Open are the open items, blocking first, then oldest.
func (b *DecisionBook) Open() []Decision {
	var out []Decision
	for _, it := range b.Items {
		if it.IsOpen() {
			out = append(out, it.clone())
		}
	}
	slices.SortStableFunc(out, func(x, y Decision) int {
		if x.Urgency != y.Urgency {
			if x.Urgency == UrgencyBlocking {
				return -1
			}
			if y.Urgency == UrgencyBlocking {
				return 1
			}
		}
		return x.CreatedAt.Compare(y.CreatedAt)
	})
	return out
}

// ApprovedSeries are the plan series the user approved (option 0 of a
// decision with Series), for start_next_in_series.
func (b *DecisionBook) ApprovedSeries() [][]string {
	var out [][]string
	for _, it := range b.Items {
		if len(it.Series) > 0 && it.Status == StatusAnswered && it.Answer != nil &&
			it.Answer.OptionIndex != nil && *it.Answer.OptionIndex == 0 {
			out = append(out, slices.Clone(it.Series))
		}
	}
	return out
}

// Prune drops closed items closed more than 30 days before now; answers not
// yet delivered stay. It reports whether anything went.
func (b *DecisionBook) Prune(now time.Time) bool {
	before := len(b.Items)
	b.Items = slices.DeleteFunc(b.Items, func(it Decision) bool {
		if it.IsOpen() || it.ClosedAt == nil {
			return false
		}
		if it.Status == StatusAnswered && it.DeliveredAt == nil {
			return false
		}
		return now.Sub(*it.ClosedAt) > KeepClosedDecisions
	})
	return len(b.Items) != before
}

// DecisionAnswersMessage is the [KoeCode] prompt that carries the user's
// answers to Koe, all in one message. In English, like every text for the
// models.
func DecisionAnswersMessage(items []Decision) string {
	lines := make([]string, len(items))
	for i, it := range items {
		var what string
		if it.Kind == DecisionAction {
			what = "marked as done"
			if s := it.AnswerSummary(); s != "" {
				what = "marked as done: " + s
			}
		} else {
			what = "answered: " + it.AnswerSummary()
		}
		line := fmt.Sprintf("- «%s» (decision %s) — the user %s", it.Title, strings.ToUpper(it.ID), what)
		if it.Answer != nil && it.Answer.Device != "" {
			line += " (from " + it.Answer.Device + ")"
		}
		lines[i] = line
	}
	header := "The user answered from the decision inbox:"
	if len(items) != 1 {
		header = fmt.Sprintf("The user answered %d items of the decision inbox:", len(items))
	}
	const footer = "Act on it now: pass the answer to the session that needs it, or carry it out yourself. It is the user's own answer, recorded by KoeCode."
	// The titles are Koe's and the answers the user's: no line of them
	// passes for the engine's [KoeCode] header.
	return provenance.AppMessagePrefix + header + "\n" + provenance.Neutralize(strings.Join(lines, "\n")) + "\n\n" + footer
}
