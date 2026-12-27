// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
)

// «What Koe did»: the log's entries turned into the items the user reads. The
// steps of one delegation become one item; names come from the lookups when
// the log is read, so a renamed session shows its current name.

// LogLookup resolves what the items show. Nil functions find nothing.
type LogLookup struct {
	SessionName    func(sessionID string) string
	SessionProject func(sessionID string) string
	ProjectName    func(projectID string) string
	PlanProject    func(planID string) string
}

func call(f func(string) string, v string) string {
	if f == nil || v == "" {
		return ""
	}
	return f(v)
}

// LogItem is one item of the feed.
type LogItem struct {
	// ID is the delegation's id (lower case) for delegations and actions, "entry-<n>"
	// (the line of the file) for the rest.
	ID   string
	At   time.Time
	Kind LogKind
	// Action is the plan tool of an action.
	Action  PlanAction
	Outcome LogOutcome
	// SessionID and ProjectID are "" when none.
	SessionID   string
	SessionName string
	ProjectID   string
	ProjectName string
	// Text is the delegated message, the plan («3 · Title») or the
	// decision's title.
	Text   string
	Reason string
	// Answer is the user's answer to a decision.
	Answer         string
	DecisionStatus DecisionStatus
	// DecisionID is the inbox item a decision item is about.
	DecisionID string
	// WakeSessions are the sessions a wake was about, by name, and
	// WakeEventCount how many events it carried (wake only).
	WakeSessions   []string
	WakeEventCount int
	// Paused: the pause was turned on (pause only).
	Paused bool
	// NeedsLook marks what the user should look at first («Review»): an
	// action under a rule, a delegation that went out, a message imitating
	// one.
	NeedsLook bool
	// ContextBefore and ContextAfter are a project's context before and
	// after the change, whole (project_context only).
	ContextBefore string
	ContextAfter  string
}

// LogPageSize is how many items a page holds.
const LogPageSize = 100

// LogItems turns entries (oldest first, as the file holds them) into the
// feed's items, newest first.
func LogItems(entries []LogEntry, lookup LogLookup) []LogItem {
	var items []LogItem
	delegationIndex := map[string]int{}
	for index, e := range entries {
		entryID := fmt.Sprintf("entry-%d", index)
		switch e.Kind {
		case LogDelegation:
			rec := e.Delegation
			if rec == nil {
				continue
			}
			key := strings.ToUpper(rec.ID)
			if pos, ok := delegationIndex[key]; ok {
				items[pos].Outcome = rec.Outcome
				if rec.SessionName != "" {
					items[pos].SessionName = rec.SessionName
				}
				continue
			}
			delegationIndex[key] = len(items)
			items = append(items, delegationItem(*rec, e.At, LogDelegation))
		case LogAction:
			if e.Delegation == nil || e.Delegation.Action == "" {
				continue
			}
			item := delegationItem(*e.Delegation, e.At, LogAction)
			item.ProjectID = call(lookup.PlanProject, e.Delegation.PlanID)
			items = append(items, item)
		case LogDecision:
			d := e.Decision
			if d == nil {
				continue
			}
			item := LogItem{ID: entryID, At: e.At, Kind: LogDecision, Text: d.Title, DecisionStatus: d.Status, DecisionID: d.ID,
				Answer: d.AnswerSummary(), SessionID: d.Cause.SessionID, ProjectID: d.ProjectID}
			if item.ProjectID == "" {
				item.ProjectID = call(lookup.SessionProject, d.Cause.SessionID)
			}
			items = append(items, item)
		case LogWake:
			item := LogItem{ID: entryID, At: e.At, Kind: LogWake, WakeEventCount: len(e.Events), WakeSessions: []string{}}
			for _, ev := range e.Events {
				if name := call(lookup.SessionName, ev.SessionID); name != "" && !slices.Contains(item.WakeSessions, name) {
					item.WakeSessions = append(item.WakeSessions, name)
				}
			}
			items = append(items, item)
		case LogPause:
			items = append(items, LogItem{ID: entryID, At: e.At, Kind: LogPause, Paused: e.Detail == PauseDetailPaused})
		case LogProjectContext:
			c := e.ProjectContext
			if c == nil {
				continue
			}
			// Koe reviews these; the user sees who changed what.
			items = append(items, LogItem{ID: entryID, At: e.At, Kind: LogProjectContext,
				SessionID: c.SessionID, SessionName: c.SessionName, ProjectID: c.ProjectID, ProjectName: c.ProjectName,
				ContextBefore: c.Before, ContextAfter: c.After})
		}
	}
	for i := range items {
		item := &items[i]
		if item.SessionID != "" {
			if name := call(lookup.SessionName, item.SessionID); name != "" {
				item.SessionName = name
			}
			if item.ProjectID == "" {
				item.ProjectID = call(lookup.SessionProject, item.SessionID)
			}
		}
		// The project's name now; the one it had then when it is gone.
		if name := call(lookup.ProjectName, item.ProjectID); name != "" || item.Kind != LogProjectContext {
			item.ProjectName = name
		}
		switch {
		case item.Kind == LogAction && item.Outcome == OutcomeDone,
			item.Kind == LogDelegation && (item.Outcome == OutcomeSent || item.Outcome == OutcomeVerified || item.Outcome == OutcomeImitation):
			item.NeedsLook = true
		}
	}
	slices.Reverse(items)
	return items
}

func delegationItem(rec LogDelegationStep, at time.Time, kind LogKind) LogItem {
	return LogItem{
		ID: strings.ToLower(rec.ID), At: at, Kind: kind, Action: rec.Action, Outcome: rec.Outcome,
		SessionID: rec.SessionID, SessionName: rec.SessionName, Text: rec.Message, Reason: rec.Reason,
	}
}

// LogPage is one page, newest first, of the items older than before (all
// when before is nil), and whether more remain.
func LogPage(items []LogItem, before *time.Time, limit int) ([]LogItem, bool) {
	older := items
	if before != nil {
		older = nil
		for _, it := range items {
			if it.At.Before(*before) {
				older = append(older, it)
			}
		}
	}
	if len(older) <= limit {
		return slices.Clone(older), false
	}
	return slices.Clone(older[:limit]), true
}

// FindLogItem is the item with id (case aside), if any.
func FindLogItem(items []LogItem, id string) (LogItem, bool) {
	i := slices.IndexFunc(items, func(it LogItem) bool { return strings.EqualFold(it.ID, id) })
	if i < 0 {
		return LogItem{}, false
	}
	return items[i], true
}

// Disagreement is the [KoeCode] note «I didn't agree» leaves for Koe: what it
// did, in words for Koe, and the user's comment.
func Disagreement(item LogItem, comment string) string {
	stamp := item.At.UTC().Format(time.RFC3339)
	if item.Kind == LogProjectContext {
		// Not Koe's doing: Koe keeps the projects' context.
		who, project := "a session", "a project"
		if item.SessionName != "" {
			who = "the session '" + item.SessionName + "'"
		}
		if item.ProjectName != "" {
			project = "project '" + item.ProjectName + "'"
		}
		who, project = provenance.Neutralize(who), provenance.Neutralize(project)
		return provenance.AppMessagePrefix + "The user disagreed with a change " + who + " made to the context of " + project + " (" + stamp + "). " +
			"Their comment: «" + provenance.Neutralize(comment) + "». Review the context with list_projects and change it with update_project as they ask; " +
			"if the session should write it differently from now on, tell it with send_message."
	}
	var what string
	switch item.Kind {
	case LogDelegation:
		session := item.SessionName
		if session == "" {
			session = "a session"
		}
		what = fmt.Sprintf("you sent to '%s': «%s»", session, provenance.Neutralize(item.Text))
		switch item.Action {
		case ActionAnswerQuestion:
			what = fmt.Sprintf("you answered the question of '%s' with %s", session, provenance.Neutralize(item.Text))
		case ActionPassQuestion:
			what = fmt.Sprintf("you handed the question of '%s' to the user with your note «%s»", session, provenance.Neutralize(item.Text))
		}
		if item.Reason != "" {
			what += " (your reason: " + item.Reason + ")"
		}
	case LogAction:
		verb := "integrated"
		if item.Action == PlanActionStart {
			verb = "started"
		}
		what = fmt.Sprintf("you %s plan %s on your own", verb, item.Text)
	case LogDecision:
		what = "your inbox item «" + item.Text + "»"
	case LogWake:
		what = "what you did after a wake"
	default:
		what = "the pause"
	}
	// what and the comment quote Koe's, the sessions' and the user's text:
	// none of it passes for the engine's [KoeCode] header.
	return provenance.AppMessagePrefix + "The user disagreed with something you did on your own (" + stamp + "): " + provenance.Neutralize(what) +
		". Their comment: «" + provenance.Neutralize(comment) + "». " +
		"Take it as their preference: record it in your memory (" + session.KoeMemoryFile + " in your working directory) so you follow it from now on, and acknowledge it briefly the next time you talk."
}
