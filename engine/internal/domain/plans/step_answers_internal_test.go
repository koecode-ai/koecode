// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The steps of stoppedPlan.
const (
	stoppedBlock  = "aaaaaaaa-0000-4000-8000-000000000001"
	stoppedWriter = "aaaaaaaa-0000-4000-8000-000000000002"
	stoppedLeaf   = "aaaaaaaa-0000-4000-8000-000000000003"
	stoppedReview = "aaaaaaaa-0000-4000-8000-000000000004"
	// Shapes a plan seldom has, which an answer meets all the same.
	stoppedAlone      = "aaaaaaaa-0000-4000-8000-000000000005"
	stoppedOrphan     = "aaaaaaaa-0000-4000-8000-000000000006"
	stoppedBare       = "aaaaaaaa-0000-4000-8000-000000000007"
	stoppedBareWriter = "aaaaaaaa-0000-4000-8000-000000000008"
	stoppedBareLeaf   = "aaaaaaaa-0000-4000-8000-000000000009"
)

// stoppedSteps are the steps of stoppedPlan, in order.
var stoppedSteps = []string{stoppedBlock, stoppedWriter, stoppedLeaf, stoppedReview,
	stoppedAlone, stoppedOrphan, stoppedBare, stoppedBareWriter, stoppedBareLeaf}

// stoppedPlan is a plan with that status of a block (#1) with its contract
// step (#2), a work step (#3) and its review (#4), as a launched plan has
// them, all started: what the tests of a stop and of its answers stop.
// After them, a step alone (#5), a contract step no step holds (#6), and a
// block without a contract (#7) with the contract step that has not
// written it (#8) and a work step (#9).
func stoppedPlan(status koewire.PlanStatus) *Record {
	step := func(id string, number int64, kind koewire.PlanStepKind, parent string) koewire.PlanStep {
		s := koewire.PlanStep{ID: id, Number: number, Title: "Step", Kind: kind, Mode: koewire.PlanStepModeSerial, DependsOn: []string{}, StartedAt: new(int64(1))}
		if parent != "" {
			s.ParentID = &parent
		}
		return s
	}
	r := &Record{Plan: koewire.Plan{ID: "aaaaaaaa-0000-4000-8000-000000000000", Number: 1, Status: status, Run: &koewire.PlanRunInfo{}, Steps: []koewire.PlanStep{
		step(stoppedBlock, 1, koewire.PlanStepKindWork, ""), step(stoppedWriter, 2, koewire.PlanStepKindContract, stoppedBlock),
		step(stoppedLeaf, 3, koewire.PlanStepKindWork, stoppedBlock), step(stoppedReview, 4, koewire.PlanStepKindReview, stoppedBlock),
		step(stoppedAlone, 5, koewire.PlanStepKindWork, ""), step(stoppedOrphan, 6, koewire.PlanStepKindContract, ""),
		step(stoppedBare, 7, koewire.PlanStepKindWork, ""), step(stoppedBareWriter, 8, koewire.PlanStepKindContract, stoppedBare),
		step(stoppedBareLeaf, 9, koewire.PlanStepKindWork, stoppedBare),
	}}}
	r.Step(stoppedBlock).Contract = &koewire.PlanContract{Criteria: []koewire.PlanCriterion{{Text: "It works.", Check: "Run it."}}}
	for _, id := range []string{stoppedWriter, stoppedLeaf, stoppedReview, stoppedAlone, stoppedOrphan, stoppedBareWriter, stoppedBareLeaf} {
		r.Step(id).StartCommit = new("c0")
	}
	return r
}

// answersTaken is what the engine does with each answer to the stopped
// step id of the plan r, each tried on a copy of the plan: whether it takes
// it. An answer it refuses says why to a person too (RpcError.detail), and
// one with a text that it takes is given to a fresh agent.
func answersTaken(t *testing.T, r *Record, id string) map[koewire.PlanStopAnswer]bool {
	t.Helper()
	taken := func(answer koewire.PlanStopAnswer, err error) bool {
		t.Helper()
		if err == nil {
			return true
		}
		if re, ok := errors.AsType[*rpc.Error](err); !ok || re.Detail == nil || !strings.HasPrefix(re.Detail.Code, "plan_error_") {
			t.Errorf("the refusal of the answer %q says nothing to a client: %v", answer, err)
		}
		return false
	}
	takes := map[koewire.PlanStopAnswer]bool{}
	try := jsonfile.Clone(*r)
	_, err := try.answerStep(id, StepAnswer{}, 3)
	takes[koewire.PlanStopAnswerAsIs] = taken(koewire.PlanStopAnswerAsIs, err)
	try = jsonfile.Clone(*r)
	_, err = try.answerStep(id, StepAnswer{Text: "Do it this way."}, 3)
	if takes[koewire.PlanStopAnswerText] = taken(koewire.PlanStopAnswerText, err); err == nil && try.stepPrivate(id).Answer != "Do it this way." {
		t.Errorf("an answer with a text was taken and no agent is given it: %+v", try.stepPrivate(id))
	}
	try = jsonfile.Clone(*r)
	_, _, err = try.skipStep(id, 3)
	takes[koewire.PlanStopAnswerSkip] = taken(koewire.PlanStopAnswerSkip, err)
	return takes
}

// What a stopped step tells a client of its stop, what waits to be approved
// and the answers the engine takes (PlanStop.approval, PlanStop.answers),
// is what answering and skipping it do: for each kind of stop, each answer
// is told when, and only when, the engine takes it. An answer with a text
// counts as taken when a fresh agent is given it.
func TestStopTellsTheAnswersTheEngineTakes(t *testing.T) {
	const block, writer, leaf, review = stoppedBlock, stoppedWriter, stoppedLeaf, stoppedReview
	plan := stoppedPlan
	stop := func(r *Record, id string, reason koewire.PlanStopReason) {
		r.Step(id).Stop = &koewire.PlanStop{Reason: reason, At: 2}
	}
	asIs, text, skip := koewire.PlanStopAnswerAsIs, koewire.PlanStopAnswerText, koewire.PlanStopAnswerSkip
	tests := []struct {
		name     string
		record   func() (*Record, string)
		approval koewire.PlanApproval
		answers  []koewire.PlanStopAnswer
	}{
		{"the question of the agent of a step", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			stop(r, leaf, koewire.PlanStopReasonQuestion)
			return r, leaf
		}, "", []koewire.PlanStopAnswer{text, skip}},
		{"a step whose agent says it cannot be done as asked", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			stop(r, leaf, koewire.PlanStopReasonCannot)
			return r, leaf
		}, "", []koewire.PlanStopAnswer{asIs, text, skip}},
		{"a checkpoint of a step an agent does", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			r.Step(leaf).Checkpoint = true
			stop(r, leaf, koewire.PlanStopReasonApproval)
			return r, leaf
		}, koewire.PlanApprovalCheckpoint, []koewire.PlanStopAnswer{asIs, text, skip}},
		{"the contract a contract step wrote", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			r.Step(writer).Checkpoint = true
			stop(r, writer, koewire.PlanStopReasonApproval)
			return r, writer
		}, koewire.PlanApprovalContract, []koewire.PlanStopAnswer{asIs, text}},
		{"a contract its owner changed", func() (*Record, string) {
			r := plan(koewire.PlanStatusPaused)
			r.setStepPrivate(block, func(sp *StepPrivate) { sp.Changed = true })
			stop(r, block, koewire.PlanStopReasonApproval)
			return r, block
		}, koewire.PlanApprovalChangedContract, []koewire.PlanStopAnswer{asIs, skip}},
		{"a checkpoint whose contract its owner changed", func() (*Record, string) {
			r := plan(koewire.PlanStatusPaused)
			r.Step(block).Checkpoint = true
			r.setStepPrivate(block, func(sp *StepPrivate) { sp.Changed = true })
			stop(r, block, koewire.PlanStopReasonApproval)
			return r, block
		}, koewire.PlanApprovalChangedContract, []koewire.PlanStopAnswer{asIs, skip}},
		{"a checkpoint of a step that holds others", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			r.Step(block).Checkpoint = true
			stop(r, block, koewire.PlanStopReasonApproval)
			return r, block
		}, koewire.PlanApprovalCheckpoint, []koewire.PlanStopAnswer{asIs, skip}},
		{"git in the copy of a step that holds others", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			stop(r, block, koewire.PlanStopReasonGit)
			return r, block
		}, "", []koewire.PlanStopAnswer{asIs, skip}},
		{"a review after its rounds", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			stop(r, review, koewire.PlanStopReasonRounds)
			return r, review
		}, "", []koewire.PlanStopAnswer{asIs, text, skip}},
		{"what a skipped step left", func() (*Record, string) {
			r := plan(koewire.PlanStatusNeedsAttention)
			r.Step(leaf).SkippedAt = new(int64(2))
			r.setStepPrivate(leaf, func(sp *StepPrivate) { sp.Leftovers = true })
			stop(r, leaf, koewire.PlanStopReasonGit)
			return r, leaf
		}, "", []koewire.PlanStopAnswer{asIs}},
		{"a step of a plan that was aborted", func() (*Record, string) {
			r := plan(koewire.PlanStatusAborted)
			stop(r, leaf, koewire.PlanStopReasonQuestion)
			return r, leaf
		}, "", []koewire.PlanStopAnswer{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, id := tt.record()
			sent, ok := BoardStep(r, id)
			if !ok || sent.Stop == nil {
				t.Fatal("the stopped step is not sent with its stop")
			}
			if got := deref(sent.Stop.Approval); got != tt.approval {
				t.Errorf("approval = %q, want %q", got, tt.approval)
			}
			if !slices.Equal(sent.Stop.Answers, tt.answers) || sent.Stop.Answers == nil {
				t.Errorf("answers = %v, want %v", sent.Stop.Answers, tt.answers)
			}
			// The plan's list of steps carries the same stop.
			board := Board(r)
			if listed := (&Record{Plan: board}).Step(id); listed == nil || !sameJSON(listed.Stop, sent.Stop) {
				t.Errorf("the stop in the list of steps is not the one of plan.step")
			}
			// Nothing of it is the record's: it is derived in copies, and a
			// save keeps none.
			if kept := r.Step(id).Stop; kept.Approval != nil || kept.Answers != nil {
				t.Errorf("the record got what is derived when sent: %+v", kept)
			}
			saved := jsonfile.Clone(*r)
			saved.Step(id).Stop = sent.Stop
			saved.normalize()
			if kept := saved.Step(id).Stop; kept.Approval != nil || kept.Answers != nil {
				t.Errorf("a save keeps what is derived when sent: %+v", kept)
			}
			// Each answer against what the engine does with it.
			takes := answersTaken(t, r, id)
			for _, a := range []koewire.PlanStopAnswer{asIs, text, skip} {
				if told := slices.Contains(tt.answers, a); told != takes[a] {
					t.Errorf("answer %q: told %v, and the engine takes it: %v", a, told, takes[a])
				}
			}
		})
	}
}

// The answers a stop tells are the ones the engine takes, and it refuses
// every other, whatever stopped the step: for each step of a plan, each
// reason of a stop, each status of the plan, a contract its owner changed,
// a step skipped that left something, a checkpoint and a stop an earlier
// engine recorded, an answer is told when, and only when, the engine does
// not refuse it. So a client that offers what the stop tells never has an
// answer dropped, and one that sends another is told why.
func TestEveryAnswerNotToldIsRefused(t *testing.T) {
	statuses := []koewire.PlanStatus{koewire.PlanStatusDrafting, koewire.PlanStatusRunning, koewire.PlanStatusPaused, koewire.PlanStatusNeedsAttention,
		koewire.PlanStatusCompleted, koewire.PlanStatusMerged, koewire.PlanStatusAborted, koewire.PlanStatusArchived}
	answers := []koewire.PlanStopAnswer{koewire.PlanStopAnswerAsIs, koewire.PlanStopAnswerText, koewire.PlanStopAnswerSkip}
	cases, told := 0, map[koewire.PlanStopAnswer]int{}
	either := []bool{false, true}
	for _, status := range statuses {
		for _, id := range stoppedSteps {
			for _, reason := range stopReasons(t) {
				for _, changed := range either {
					for _, skipped := range either {
						for _, checkpoint := range either {
							for _, earlier := range either {
								r := stoppedPlan(status)
								s := r.Step(id)
								s.Checkpoint = checkpoint
								if changed {
									r.setStepPrivate(id, func(sp *StepPrivate) { sp.Changed = true })
								}
								if skipped {
									s.SkippedAt = new(int64(2))
									r.setStepPrivate(id, func(sp *StepPrivate) { sp.Leftovers = true })
								}
								if earlier {
									s.Stop = &koewire.PlanStop{Reason: reason, Text: texts.PlanAgentFailure("the words of an earlier engine"), At: 2}
								} else {
									r.setStop(s, stopCause{reason: reason, text: texts.PlanStopCheckpoint(), told: "what its owner is told"}, 2)
								}
								name := fmt.Sprintf("%s, #%d, %s, changed %v, skipped %v, checkpoint %v, earlier engine %v",
									status, s.Number, reason, changed, skipped, checkpoint, earlier)
								sent, ok := BoardStep(r, id)
								if !ok || sent.Stop == nil || sent.Stop.Answers == nil {
									t.Fatalf("%s: the step is not sent with its stop and its answers", name)
								}
								if (sent.Stop.Approval != nil) != (reason == koewire.PlanStopReasonApproval) {
									t.Errorf("%s: approval is %v", name, sent.Stop.Approval)
								}
								cases++
								takes := answersTaken(t, r, id)
								for _, a := range answers {
									announced := slices.Contains(sent.Stop.Answers, a)
									if announced {
										told[a]++
									}
									if announced != takes[a] {
										t.Errorf("%s: answer %q is told %v, and the engine takes it: %v", name, a, announced, takes[a])
									}
								}
							}
						}
					}
				}
			}
		}
	}
	// The matrix is of something: every answer is told somewhere and
	// refused somewhere.
	for _, a := range answers {
		if told[a] == 0 || told[a] == cases {
			t.Errorf("answer %q is told in %d of %d cases", a, told[a], cases)
		}
	}
}

// What refuses an answer to a step, skipping it or naming it says why to its
// two readers: whoever reads the tools is told how to go on with them, and a
// person in a client a code of the catalogue with the step it is about, in
// words that name no tool.
func TestRefusalsOfAStepSayWhyToAClient(t *testing.T) {
	stopped := func(id string, reason koewire.PlanStopReason) *Record {
		r := stoppedPlan(koewire.PlanStatusNeedsAttention)
		r.Step(id).Stop = &koewire.PlanStop{Reason: reason, At: 2}
		return r
	}
	answer := func(r *Record, ref, text string) error {
		_, err := r.answerStep(ref, StepAnswer{Text: text}, 3)
		return err
	}
	skip := func(r *Record, ref string) error {
		_, _, err := r.skipStep(ref, 3)
		return err
	}
	numbered := func(n int) map[string]any { return map[string]any{"number": n, "title": "Step"} }
	tests := []struct {
		name    string
		refused func() error
		status  koewire.RPCErrorCode
		told    string // what whoever reads the tools is told, in part
		code    string
		args    map[string]any
	}{
		{"an answer to a step of a plan that is not launched", func() error {
			r := stopped(stoppedLeaf, koewire.PlanStopReasonQuestion)
			r.Plan.Status = koewire.PlanStatusAborted
			return answer(r, stoppedLeaf, "")
		}, koewire.RPCErrorCodeConflict, "only a step of a launched plan is answered", texts.CodePlanErrorPlanNotLaunched, nil},
		{"skipping a step of a plan that is not launched", func() error {
			r := stopped(stoppedLeaf, koewire.PlanStopReasonQuestion)
			r.Plan.Status = koewire.PlanStatusAborted
			return skip(r, stoppedLeaf)
		}, koewire.RPCErrorCodeConflict, "only a step of a launched plan is skipped", texts.CodePlanErrorPlanNotLaunched, nil},
		{"an answer to a step the plan does not have", func() error {
			return answer(stoppedPlan(koewire.PlanStatusRunning), "aaaaaaaa-0000-4000-8000-00000000ffff", "")
		}, koewire.RPCErrorCodeNotFound, "not found", texts.CodePlanErrorStepNotFound, nil},
		{"skipping a step the plan does not have", func() error {
			return skip(stoppedPlan(koewire.PlanStatusRunning), "aaaaaaaa-0000-4000-8000-00000000ffff")
		}, koewire.RPCErrorCodeNotFound, "not found", texts.CodePlanErrorStepNotFound, nil},
		{"an answer to a step that is no longer stopped", func() error {
			return answer(stoppedPlan(koewire.PlanStatusRunning), stoppedLeaf, "")
		}, koewire.RPCErrorCodeConflict, "is not stopped: there is nothing to answer", texts.CodePlanErrorStepNotStopped, numbered(3)},
		{"an answer that is too long", func() error {
			return answer(stopped(stoppedLeaf, koewire.PlanStopReasonQuestion), stoppedLeaf, strings.Repeat("x", maxStepBrief+1))
		}, koewire.RPCErrorCodeInvalidParams, "has an answer longer than", texts.CodePlanErrorAnswerTooLong, map[string]any{"limit": maxStepBrief}},
		{"an answer with a text to a changed contract", func() error {
			r := stopped(stoppedBlock, koewire.PlanStopReasonApproval)
			r.setStepPrivate(stoppedBlock, func(sp *StepPrivate) { sp.Changed = true })
			return answer(r, stoppedBlock, "Not so.")
		}, koewire.RPCErrorCodeInvalidParams, "update_step with `contract` and `unfreeze`", texts.CodePlanErrorAnswerChangedContract, numbered(1)},
		{"an answer with a text to a step that holds others", func() error {
			return answer(stopped(stoppedBlock, koewire.PlanStopReasonGit), stoppedBlock, "Not so.")
		}, koewire.RPCErrorCodeInvalidParams, "answer it without a text to let it go on, or skip it", texts.CodePlanErrorAnswerHoldsSteps, numbered(1)},
		{"an answer with a text to what a skipped step left", func() error {
			r := stopped(stoppedLeaf, koewire.PlanStopReasonGit)
			r.Step(stoppedLeaf).SkippedAt = new(int64(2))
			r.setStepPrivate(stoppedLeaf, func(sp *StepPrivate) { sp.Leftovers = true })
			return answer(r, stoppedLeaf, "Not so.")
		}, koewire.RPCErrorCodeInvalidParams, "which no agent does again: answer it without a text", texts.CodePlanErrorStepAlreadySkipped, numbered(3)},
		{"an answer without a text to a question", func() error {
			return answer(stopped(stoppedLeaf, koewire.PlanStopReasonQuestion), stoppedLeaf, "")
		}, koewire.RPCErrorCodeInvalidParams, "answer it with a text, or skip it", texts.CodePlanErrorAnswerQuestionNeedsText, numbered(3)},
		{"skipping a step that is done", func() error {
			r := stoppedPlan(koewire.PlanStatusRunning)
			r.Step(stoppedLeaf).FinishedAt = new(int64(2))
			return skip(r, stoppedLeaf)
		}, koewire.RPCErrorCodeConflict, "is already done", texts.CodePlanErrorStepAlreadyDone, numbered(3)},
		{"skipping a step that is skipped", func() error {
			r := stoppedPlan(koewire.PlanStatusRunning)
			r.Step(stoppedLeaf).SkippedAt = new(int64(2))
			return skip(r, stoppedLeaf)
		}, koewire.RPCErrorCodeConflict, "is already skipped", texts.CodePlanErrorStepAlreadySkipped, numbered(3)},
		{"skipping the step that writes a contract", func() error {
			return skip(stopped(stoppedWriter, koewire.PlanStopReasonApproval), stoppedWriter)
		}, koewire.RPCErrorCodeConflict, "answer it, or skip #1 «Step» whole", texts.CodePlanErrorSkipContractStep,
			map[string]any{"number": 2, "title": "Step", "holder_number": 1, "holder_title": "Step"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			re, ok := errors.AsType[*rpc.Error](tt.refused())
			if !ok || re.Code != tt.status || !strings.Contains(re.Message, tt.told) {
				t.Fatalf("refused with %v, want %s with %q", re, tt.status, tt.told)
			}
			if re.Detail == nil || re.Detail.Code != tt.code {
				t.Fatalf("a client is told %+v, want the code %s", re.Detail, tt.code)
			}
			if differs := texttest.Differs(*re.Detail, tt.args); differs != "" {
				t.Errorf("%s: %s", tt.code, differs)
			}
			if word := texttest.TextForAnAgent(*re.Detail); word != "" {
				t.Errorf("what a client shows names a tool or a parameter (%s): %s", word, re.Detail.Text)
			}
		})
	}
}
