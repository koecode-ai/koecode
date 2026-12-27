// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// What the owner of a plan made of steps decided while it ran. The plan keeps it
// (Record.Decisions) because nothing else does once it is decided: an
// answered stop is no longer in its step, and a step that was removed is
// no longer in the plan. It is written in the save of the decision itself,
// so it is there after a restart, and the plan's document is where it is
// read.

// DecisionKind is what the plan's owner did.
type DecisionKind string

const (
	// DecisionLetGo: it answered a stop without a text, so the step goes
	// on as it is.
	DecisionLetGo DecisionKind = "let_go"
	// DecisionAnswered: it answered a stop with a text, for a fresh agent
	// of the step.
	DecisionAnswered DecisionKind = "answered"
	// DecisionAnotherRound: it asked for one more round of corrections of
	// a review stopped after its rounds.
	DecisionAnotherRound DecisionKind = "another_round"
	// DecisionSkipped: it skipped the step.
	DecisionSkipped DecisionKind = "skipped"
	// DecisionChanged: it changed the steps of the launched plan.
	DecisionChanged DecisionKind = "changed"
	// DecisionAcceptedUnreviewed: whoever had the completed plan
	// integrated accepted its changes that no review covers (Text names
	// their steps, By who accepted).
	DecisionAcceptedUnreviewed DecisionKind = "accepted_unreviewed"
)

// Decision is one thing the plan's owner decided: while the plan ran, its
// answer to a stopped step, a step it skipped or a change of the plan's
// steps; and, once it was completed, that whoever had it integrated, its
// owner or not (By), accepted its changes that no review covers.
type Decision struct {
	// At is when, in milliseconds since 1970-01-01 UTC.
	At   int64        `json:"at"`
	Kind DecisionKind `json:"kind"`
	// Number and Title are the step's, in a decision about one, as they
	// were then: the step may no longer be in the plan.
	Number int64  `json:"number,omitempty"`
	Title  string `json:"title,omitempty"`
	// Reason, Why and Asked are the stop the decision answered: its reason,
	// that reason in a few words as it read then (stopWords) and what its
	// owner had to know. Empty when the step was not stopped. Why is to be
	// read by a person, and nothing is decided from it.
	Reason koewire.PlanStopReason `json:"reason,omitempty"`
	Why    string                 `json:"why,omitempty"`
	Asked  string                 `json:"asked,omitempty"`
	// Contract: the stop was for the approval of a contract, and not of a
	// checkpoint (Record.approvalOf), which its reason alone does not tell.
	Contract bool `json:"contract,omitempty"`
	// Text is the owner's answer (DecisionAnswered), what it changed
	// (DecisionChanged, DecisionSkipped with the steps it held), or the
	// steps whose changes no review covers (DecisionAcceptedUnreviewed).
	Text string `json:"text,omitempty"`
	// By is who decided, when the decision keeps it and whoever called said
	// who they are: who accepted to integrate the plan unreviewed, which
	// anyone who integrates it does, its owner or not. nil in the decisions
	// taken while the plan ran, and in one kept before this was.
	By *Decider `json:"by,omitempty"`
}

// maxDecisions is how many decisions a plan keeps, the last ones: a plan
// has at most MaxSteps steps, and one decision of each is the usual most.
const maxDecisions = 2 * MaxSteps

// decided records what the plan's owner decided, at now.
func (r *Record) decided(d Decision, now int64) {
	d.At = now
	r.Decisions = append(r.Decisions, d)
	if over := len(r.Decisions) - maxDecisions; over > 0 {
		r.Decisions = append([]Decision(nil), r.Decisions[over:]...)
	}
}

// decidedOn is the decision of kind about the step s, with its stop as it
// is now when it has one.
func (r *Record) decidedOn(s *koewire.PlanStep, kind DecisionKind, text string) Decision {
	d := Decision{Kind: kind, Number: s.Number, Title: s.Title, Text: text}
	if s.Stop != nil {
		d.Reason, d.Why, d.Asked = s.Stop.Reason, r.stopWords(s), r.stopTold(s)
		of := r.approvalOf(s)
		d.Contract = of != "" && of != koewire.PlanApprovalCheckpoint
	}
	return d
}

// decisionLines is the decision as the document gives it: in its first
// line what was stopped and why, when it answers a stop, and what the
// plan's owner did about it; then, each in a line of its own, what its
// owner had to know and what it answered, as they were written.
func decisionLines(d Decision) []string {
	step := stepName(d.Number, d.Title)
	stopped := ""
	if d.Reason != "" {
		stopped = step + " was stopped (" + d.Why + "). Its owner "
	}
	var head string
	switch d.Kind {
	case DecisionChanged:
		head = "Its owner " + d.Text + "."
	case DecisionAcceptedUnreviewed:
		// Whoever integrates the plan accepts, its owner or not: it is
		// said of who did, and of nobody when that was not kept.
		head = "Integrating it unreviewed was accepted: " + noReviewCovers(d.Text) + "."
		if d.By != nil {
			head = d.By.subject() + " accepted to integrate it unreviewed: " + noReviewCovers(d.Text) + "."
		}
	case DecisionSkipped:
		held := ""
		if d.Text != "" {
			held = " " + d.Text
		}
		if head = stopped + "skipped it" + held + "."; stopped == "" {
			head = "Its owner skipped " + step + held + "."
		}
	case DecisionAnotherRound:
		head = stopped + "asked for one more round of corrections."
	case DecisionAnswered:
		head = stopped + "answered with a text, for a fresh agent of the step."
	default:
		head = stopped + letGoWords(d) + "."
	}
	lines := []string{head}
	if asked := strings.TrimSpace(d.Asked); asked != "" {
		lines = append(lines, "  - What its owner had to know: "+docQuote(asked, "    "))
	}
	if d.Kind == DecisionAnswered {
		lines = append(lines, "  - What it answered: "+docQuote(d.Text, "    "))
	}
	return lines
}

// letGoWords is what answering the stop of d without a text decided.
func letGoWords(d Decision) string {
	switch d.Reason {
	case koewire.PlanStopReasonApproval:
		if d.Contract {
			return "approved the contract, which is frozen"
		}
		return "accepted it"
	case koewire.PlanStopReasonRounds:
		return "took the work as it is, with its blocking findings"
	case koewire.PlanStopReasonOwnership:
		return "let it go on with the files of another step it changed"
	}
	return "let it go on as it was, without a text: what stopped it is tried again"
}

// docQuote is a text of an agent's or of the plan's owner as a document
// quotes it, always at the end of its line: between quotation marks, or,
// when it has several lines, as a block of its own under that line, each
// of its lines after indent, so that it reads as a quote whatever it says.
func docQuote(text, indent string) string {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "\n") {
		return "«" + text + "»"
	}
	return "\n\n" + indent + "> " + strings.ReplaceAll(text, "\n", "\n"+indent+"> ") + "\n"
}
