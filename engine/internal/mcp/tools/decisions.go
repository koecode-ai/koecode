// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
)

// Koe's escalations to the user: post_decision, post_user_action,
// list_decisions, withdraw_decision and record_user_answer. Only the
// orchestrator's role sees them (catalog.Role.Allows), and the role comes
// from the caller's ancestry. Every escalation reaches the user as an
// alert; the engine closes it when its cause goes.

// Decisions is the book of escalations the tools use
// (autonomy.DecisionService).
type Decisions interface {
	Post(d autonomy.Decision) (autonomy.Decision, bool, error)
	Withdraw(id, reason string) (autonomy.Decision, error)
	RecordFromKoe(id string, option *int, text string) (autonomy.Decision, error)
	Book() autonomy.DecisionBook
}

// notUserTurn is the refusal of record_user_answer in a turn the user did not
// open.
const notUserTurn = "record_user_answer is accepted only in a turn the user opened (voice or typed). This turn came from a [KoeCode] message, a peer message or a task: ask the user, or let them answer the escalation."

func (t *Tools) addDecisionTools() {
	unavailable := unless("escalations are not available", func() bool { return t.deps.Decisions != nil && t.deps.Sessions != nil })
	t.funcs["post_decision"] = jsonTool("post_decision", nil, unavailable, func(_ Call, a Args) (map[string]any, error) {
		return t.postDecision(a, autonomy.DecisionChoice)
	})
	t.funcs["post_user_action"] = jsonTool("post_user_action", nil, unavailable, func(_ Call, a Args) (map[string]any, error) {
		return t.postDecision(a, autonomy.DecisionAction)
	})
	t.funcs["list_decisions"] = jsonTool("list_decisions", nil, unavailable, func(_ Call, a Args) (map[string]any, error) {
		return t.listDecisions(a)
	})
	t.funcs["withdraw_decision"] = jsonTool("withdraw_decision", nil, unavailable, func(_ Call, a Args) (map[string]any, error) {
		return t.withdrawDecision(a)
	})
	t.funcs["record_user_answer"] = jsonTool("record_user_answer", nil, unavailable, t.recordUserAnswer)
}

// postDecision runs post_decision and post_user_action, for a decision or a
// user action.
func (t *Tools) postDecision(args Args, kind autonomy.DecisionKind) (map[string]any, error) {
	var sessionID, projectID string
	if q := args.str("session"); q != "" {
		s, ok := t.findSessionStrict(q)
		if !ok {
			return nil, toolFailure("session '" + q + "' not found (use UUID or exact name)")
		}
		sessionID = s.ID
		if s.ProjectID != nil {
			projectID = *s.ProjectID
		}
	}
	if q := args.str("project"); q != "" {
		p, ok := t.findProjectStrict(q)
		if !ok {
			return nil, toolFailure("project '" + q + "' not found (use UUID or exact name)")
		}
		projectID = p.ID
	}
	_, hasProject := t.deps.Sessions.Project(projectID)
	hasProject = hasProject && projectID != ""

	options := decisionOptions(args["options"])
	var series []string
	if refs, ok := args["plan_series"].([]any); ok && len(refs) > 0 {
		if kind != autonomy.DecisionChoice {
			return nil, toolFailure("plan_series goes with post_decision")
		}
		if !hasProject {
			return nil, toolFailure("plan_series needs `project` (or a `session` of the project)")
		}
		if t.deps.Plans == nil {
			return nil, toolFailure("plans are not available")
		}
		for _, ref := range refs {
			rec, err := t.deps.Plans.ResolvePlan(projectID, planRef(ref))
			if err != nil {
				return nil, err
			}
			series = append(series, rec.Plan.ID)
		}
		if len(slices.Compact(slices.Sorted(slices.Values(series)))) != len(series) {
			return nil, toolFailure("a plan appears twice in plan_series")
		}
		// Approval is option 0: the engine words the options, not Koe, by
		// id; the label is the English fallback the clients may replace.
		options = autonomy.SeriesOptions()
	}
	var recommendation *int
	if v, ok := args["recommendation"]; ok && v != nil {
		recommendation = optionIndex(v, options)
		if recommendation == nil {
			return nil, toolFailure("recommendation must be an option's index (0-based) or label")
		}
	}
	urgency := autonomy.DecisionUrgency(args.str("urgency"))
	if urgency == "" {
		urgency = autonomy.UrgencyNormal
	}
	if urgency != autonomy.UrgencyNormal && urgency != autonomy.UrgencyBlocking {
		return nil, toolFailure("urgency must be normal or blocking")
	}

	// The cause: what the escalation is about, which closes it when it
	// goes (the session's open request, the session, the plan).
	cause := autonomy.DecisionCause{SessionID: sessionID}
	switch request := args.str("request"); request {
	case "":
	case "permission", "question":
		if sessionID == "" {
			return nil, toolFailure("`request` needs `session`")
		}
		cause.Request = autonomy.RequestKind(request)
	default:
		return nil, toolFailure("request must be permission or question")
	}
	planArg := planRef(args["plan"])
	if planArg != "" {
		if !hasProject {
			return nil, toolFailure("`plan` needs `project` (or a `session` of the project)")
		}
		if t.deps.Plans == nil {
			return nil, toolFailure("plans are not available")
		}
		rec, err := t.deps.Plans.ResolvePlan(projectID, planArg)
		if err != nil {
			return nil, err
		}
		cause.PlanID = rec.Plan.ID
	}

	d, isNew, err := t.deps.Decisions.Post(autonomy.Decision{
		Kind: kind, Topic: args.str("topic"), Title: args.str("title"), Context: args.str("context"),
		Options: options, Recommendation: recommendation, RecommendationReason: args.str("recommendation_reason"),
		ProjectID: projectID, Cause: cause, Urgency: urgency, Series: series,
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{"success": true, "id": strings.ToUpper(d.ID), "status": string(d.Status)}
	if !isNew {
		out["note"] = "an open item with this title and origin already existed: it was updated, not duplicated"
	}
	return out, nil
}

// listDecisions runs list_decisions.
func (t *Tools) listDecisions(args Args) (map[string]any, error) {
	book := t.deps.Decisions.Book()
	newest := func(items []autonomy.Decision) []autonomy.Decision {
		slices.SortStableFunc(items, func(x, y autonomy.Decision) int { return y.CreatedAt.Compare(x.CreatedAt) })
		return items
	}
	var items []autonomy.Decision
	switch state := args.str("state"); state {
	case "", "open":
		// Answers Koe has not been told about yet count as news.
		items = append(book.Open(), book.Undelivered()...)
	case "all":
		items = newest(slices.Clone(book.Items))
	case "answered", "resolved", "withdrawn":
		for _, it := range book.Items {
			if string(it.Status) == state {
				items = append(items, it)
			}
		}
		items = newest(items)
	default:
		return nil, toolFailure("state must be open, answered, resolved, withdrawn or all")
	}
	projects := t.projectsByID()
	out := make([]map[string]any, len(items))
	for i, it := range items {
		out[i] = t.decisionSummary(it, projects)
	}
	return map[string]any{"decisions": out}, nil
}

// decisionSummary is what the tools tell of an inbox item.
func (t *Tools) decisionSummary(it autonomy.Decision, projects projectIndex) map[string]any {
	d := map[string]any{
		"id":         strings.ToUpper(it.ID),
		"kind":       string(it.Kind),
		"title":      provenance.Label(it.Title),
		"status":     string(it.Status),
		"urgency":    string(it.Urgency),
		"created_at": isoTime(it.CreatedAt.UnixMilli()),
	}
	if it.Topic != "" {
		d["topic"] = provenance.Label(it.Topic)
	}
	if len(it.Options) > 0 {
		labels := make([]string, len(it.Options))
		for i, o := range it.Options {
			labels[i] = o.Label
		}
		d["options"] = labels
	}
	if it.Cause.SessionID != "" {
		if s, ok := t.deps.Sessions.Session(it.Cause.SessionID); ok {
			d["session"] = s.Name
		}
	}
	if it.ProjectID != "" {
		if p, ok := projects.Project(it.ProjectID); ok {
			d["project"] = p.Name
		}
	}
	if a := it.AnswerSummary(); a != "" {
		d["answer"] = a
	}
	if it.Status == autonomy.StatusAnswered {
		d["answer_delivered"] = it.DeliveredAt != nil
	}
	if it.ClosedReason != "" {
		d["closed_reason"] = it.ClosedReason
	}
	if it.ClosedAt != nil {
		d["closed_at"] = isoTime(it.ClosedAt.UnixMilli())
	}
	if by := closerText(it.ClosedBy); by != "" {
		d["closed_by"] = by
	}
	return d
}

// closerText is who closed an item, in words: «the user (iPhone)», «Koe»,
// «session «name»» or «its event»; "" when not recorded.
func closerText(c *autonomy.DecisionCloser) string {
	if c == nil {
		return ""
	}
	switch c.Kind {
	case autonomy.CloserUser:
		if c.Name != "" {
			return "the user (" + c.Name + ")"
		}
		return "the user"
	case autonomy.CloserKoe:
		return "Koe"
	case autonomy.CloserSession:
		return "session «" + provenance.Label(c.Name) + "»"
	case autonomy.CloserEvent:
		return "its event"
	}
	return string(c.Kind)
}

// withdrawDecision runs withdraw_decision.
func (t *Tools) withdrawDecision(args Args) (map[string]any, error) {
	id := args.str("id")
	if !ids.IsUUID(id) {
		return nil, toolFailure("missing or invalid id")
	}
	reason := args.str("reason")
	if reason == "" {
		reason = "withdrawn by Koe"
	}
	d, err := t.deps.Decisions.Withdraw(id, reason)
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "id": strings.ToUpper(d.ID), "status": string(d.Status)}, nil
}

// recordUserAnswer runs record_user_answer: only in a turn of Koe's that the
// user opened, by voice or typing.
func (t *Tools) recordUserAnswer(c Call, args Args) (map[string]any, error) {
	id := args.str("id")
	if !ids.IsUUID(id) {
		return nil, toolFailure("missing or invalid id")
	}
	if !t.turnByUser(c.Session) {
		return nil, toolFailure(notUserTurn)
	}
	book := t.deps.Decisions.Book()
	item, ok := book.Item(id)
	if !ok {
		return nil, toolFailure("no decision " + strings.ToUpper(id))
	}
	var option *int
	if v, ok := args["option"]; ok && v != nil {
		option = optionIndex(v, item.Options)
		if option == nil {
			return nil, toolFailure("option must be an option's index (0-based) or label")
		}
	}
	d, err := t.deps.Decisions.RecordFromKoe(item.ID, option, args.str("answer"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "id": strings.ToUpper(d.ID), "answer": d.AnswerSummary()}, nil
}

// koeTurn is how Koe's current turn opened, for what it sends: by the
// user (turnByUser), or typed on a local client that does not speak as the
// user (autonomy.KoeSendRequest.LocalTurn).
func (t *Tools) koeTurn(sessionID string) (byUser, local bool) {
	if t.deps.TurnOpening == nil || sessionID == "" {
		return false, false
	}
	o, ok := t.deps.TurnOpening(sessionID)
	if !ok {
		return false, false
	}
	return o.ByUser(), o.Origin.Kind == provenance.KindLocal && !o.Mixed
}

// koeFootprintTurn reports whether the user opened Koe's current turn for
// its footprint (session.TurnOpening.ByUserForFootprint: a device's or a
// local prompt, nothing else within it); without the engine's record,
// never.
func (t *Tools) koeFootprintTurn(sessionID string) bool {
	if t.deps.TurnOpening == nil || sessionID == "" {
		return false
	}
	o, ok := t.deps.TurnOpening(sessionID)
	return ok && o.ByUserForFootprint()
}

// turnByUser reports whether the user opened the session's current turn
// (session.TurnOpening.ByUser); without the engine's record, never.
func (t *Tools) turnByUser(sessionID string) bool {
	if t.deps.TurnOpening == nil || sessionID == "" {
		return false
	}
	o, ok := t.deps.TurnOpening(sessionID)
	return ok && o.ByUser()
}

// decisionOptions are options as strings or {label, detail} objects.
func decisionOptions(v any) []autonomy.DecisionOption {
	items, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []autonomy.DecisionOption
	for _, item := range items {
		switch o := item.(type) {
		case string:
			out = append(out, autonomy.DecisionOption{Label: o})
		case map[string]any:
			if label, ok := Args(o).strOK("label"); ok {
				out = append(out, autonomy.DecisionOption{Label: label, Detail: Args(o).str("detail")})
			}
		}
	}
	return out
}

// optionIndex is an index (a number or a numeric string), an option's
// label or its id, regardless of case; nil when it names no option.
//
// It is not autonomy.ResolveQuestionAnswer, on purpose: that one reads the
// user's spoken choice in a session's question dialog, counted from 1
// («la segunda», «2», «sí»), while post_decision's `recommendation` and
// record_user_answer's `option` name an option of an inbox item by a 0-based
// index, a label or the option's id (the engine's series options). Resolving
// them with it would move every numbered pick one option along.
func optionIndex(v any, options []autonomy.DecisionOption) *int {
	inRange := func(i int) *int {
		if i < 0 || i >= len(options) {
			return nil
		}
		return &i
	}
	switch n := v.(type) {
	case float64:
		if n != math.Trunc(n) {
			return nil
		}
		return inRange(int(n))
	case int:
		return inRange(n)
	case int64:
		return inRange(int(n))
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return nil
		}
		if i, err := strconv.Atoi(s); err == nil {
			return inRange(i)
		}
		for i, o := range options {
			if strings.EqualFold(o.Label, s) || (o.ID != "" && strings.EqualFold(o.ID, s)) {
				return &i
			}
		}
	}
	return nil
}

// TurnOpening is what the tools read of a session's current turn
// (session.Manager.TurnOpening).
type TurnOpening func(sessionID string) (session.TurnOpening, bool)
