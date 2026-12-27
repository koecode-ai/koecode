// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"encoding/json"
	"errors"
	"go/ast"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/gofiles"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/koegen"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// schemaDir is the schema of the protocol, from this package.
const schemaDir = "../../../../protocol/schema/koewire"

// stopReasons are the values of PlanStopReason, as the schema lists them.
func stopReasons(t *testing.T) []koewire.PlanStopReason {
	t.Helper()
	raw, err := os.ReadFile(schemaDir + "/defs/PlanStopReason.json")
	if err != nil {
		t.Fatal(err)
	}
	var def struct {
		Enum []koewire.PlanStopReason `json:"enum"`
	}
	if err := json.Unmarshal(raw, &def); err != nil || len(def.Enum) == 0 {
		t.Fatalf("the values of PlanStopReason: %v, %v", def.Enum, err)
	}
	return def.Enum
}

// Every cause a step stops for is worded twice from the same facts: for a
// person, a code of the catalogue of its own with those facts as its
// arguments, whose English names no tool and no parameter; and for the
// plan's owner, the words that say how it is answered. The causes are the
// functions that return one (all of them, read from the package), and
// between them they cover every value of PlanStopReason.
func TestEveryStopIsWordedForItsTwoReaders(t *testing.T) {
	holder := &koewire.PlanStep{ID: "h", Number: 4, Title: "Block", Contract: &koewire.PlanContract{Criteria: []koewire.PlanCriterion{
		{Text: "It builds.", Check: "Build it."}, {Text: "Its tests pass.", Check: "Run them."},
	}}}
	review := &koewire.PlanStep{ID: "r", Number: 7, Title: "Review", Kind: koewire.PlanStepKindReview}
	blocking := []koewire.PlanFinding{{Text: "It leaks a file."}, {Text: "It ignores the error."}, {Text: "It has no test."}}
	onOther := &offBranchError{gitError: gitError{Message: "/w/copy is not on its branch plan/x: it is on side"}, Dir: "/w/copy", Branch: "plan/x", Other: "side"}
	detached := &offBranchError{gitError: gitError{Message: "/w/copy is not on its branch plan/x: its HEAD is detached at 0a1b2c3"}, Dir: "/w/copy", Branch: "plan/x", Commit: "0a1b2c3"}
	unread := &offBranchError{gitError: gitError{Message: "/w/copy is not on its branch plan/x: its HEAD is detached"}, Dir: "/w/copy", Branch: "plan/x"}
	failed := errors.New("exit status 128: the index is locked")
	lane := &koewire.PlanLane{Path: "/w/lane", Branch: "plan/x-lane"}
	conflict := &MergeConflict{Files: []string{"a.go", "b.go"}}
	many := make([]string, maxFilesTold+3)
	for i := range many {
		many[i] = "pkg/f" + strconv.Itoa(i) + ".go"
	}
	others := []othersChanged{
		{Owner: stepPaths{Number: 5, Title: "Docs"}, Files: []string{"docs/a.md"}},
		{Owner: stepPaths{Number: 6, Title: "Package"}, Files: many},
	}

	cases := []struct {
		maker string // the function that makes the cause
		cause stopCause
		code  string
		// facts are told to both readers, each in its words.
		facts []string
	}{
		{"stopQuestion", stopQuestion("Which port does it listen on?"), texts.CodePlanStopQuestion, []string{"Which port does it listen on?"}},
		{"stopCannot", stopCannot("The library has no such call."), texts.CodePlanStopCannot, []string{"The library has no such call."}},
		{"stopContractWritten", stopContractWritten(holder), texts.CodePlanStopContractWritten, []string{"#4", "Block", "2"}},
		{"stopContractChanged", stopContractChanged(holder), texts.CodePlanStopContractChanged, []string{"2"}},
		{"stopCheckpoint", stopCheckpoint(), texts.CodePlanStopCheckpoint, []string{"checkpoint"}},
		{"stopCutOff", stopCutOff(agentNotClosed()), texts.CodePlanStopCutOffSilent, []string{"twice", "the step"}},
		{"stopCutOff", stopCutOff(agentNotLaunched(failed)), texts.CodePlanStopCutOff, []string{failed.Error()}},
		{"stopCutOff", stopCutOff(agentFailure("the model is overloaded", agentNotClosed())), texts.CodePlanStopCutOff, []string{"the model is overloaded"}},
		{"stopAgentCannotRun", stopAgentCannotRun(failed), texts.CodePlanStopAgentCannotRun, []string{failed.Error()}},
		{"stopCopyNotMade", stopCopyNotMade(failed), texts.CodePlanStopCopyNotMade, []string{failed.Error()}},
		{"stopGit", stopGit("/w/copy", failed), texts.CodePlanStopGitFailed, []string{failed.Error()}},
		{"stopGit", stopGit("/w/copy", onOther), texts.CodePlanCopyOnOtherBranch, []string{"/w/copy", "plan/x", "side"}},
		{"stopGit", stopGit("/w/copy", detached), texts.CodePlanCopyDetached, []string{"/w/copy", "plan/x", "0a1b2c3"}},
		{"stopGit", stopGit("/w/copy", unread), texts.CodePlanStopGitFailed, []string{"/w/copy", "plan/x"}},
		{"stopMergeUnresolved", stopMergeUnresolved("/w/copy", conflict.Files), texts.CodePlanStopMergeUnresolved, []string{"/w/copy", "a.go, b.go"}},
		{"stopMergeFailed", stopMergeFailed(lane, true, conflict), texts.CodePlanStopMergeConflict, []string{"plan/x-lane", "a.go, b.go"}},
		{"stopMergeFailed", stopMergeFailed(lane, false, conflict), texts.CodePlanStopMergeConflict, []string{"plan/x-lane", "/w/lane", "a.go, b.go"}},
		{"stopMergeFailed", stopMergeFailed(lane, true, failed), texts.CodePlanStopGitFailed, []string{failed.Error()}},
		{"stopLeftovers", stopLeftovers("/w/copy", failed), texts.CodePlanStopLeftoversNotSetAside, []string{"/w/copy", failed.Error()}},
		{"stopLeftovers", stopLeftovers("/w/copy", onOther), texts.CodePlanStopLeftoversOffBranch, []string{"could not be set aside", "/w/copy", "plan/x", "side"}},
		{"stopLeftovers", stopLeftovers("/w/copy", detached), texts.CodePlanStopLeftoversOffBranch, []string{"could not be set aside", "/w/copy", "plan/x", "0a1b2c3"}},
		{"stopLeftovers", stopLeftovers("/w/copy", unread), texts.CodePlanStopLeftoversNotSetAside, []string{"could not be set aside", "/w/copy", "plan/x"}},
		{"stopRounds", stopRounds(review, blocking, false), texts.CodePlanStopRoundsSpent, []string{"3", strconv.Itoa(maxCorrectionRounds)}},
		{"stopRounds", stopRounds(review, blocking, true), texts.CodePlanStopRoundsNoRoom, []string{"3", strconv.Itoa(MaxSteps)}},
		{"stopOthersFiles", stopOthersFiles(others, true), texts.CodePlanStopOthersFiles, []string{strconv.Itoa(1 + len(many)), "docs/a.md", "#5", "Docs", "#6", "Package", many[0], many[maxFilesTold-1] + " and 3 more"}},
		{"stopOthersFiles", stopOthersFiles(others, false), texts.CodePlanStopOthersFiles, []string{"docs/a.md", "#6"}},
		{"stopGrowth", stopGrowth(&growthError{asked: 4, added: 10, limit: 12}), texts.CodePlanStopGrowth, []string{"4", "10", "12"}},
	}

	model, err := koegen.Load(schemaDir)
	if err != nil {
		t.Fatal(err)
	}
	catalogue := map[string]*koegen.TextEntry{}
	for _, e := range model.Texts {
		catalogue[e.Code] = e
	}
	reasons := stopReasons(t)
	told := map[koewire.PlanStopReason]bool{}
	reasonOf := map[string]koewire.PlanStopReason{}
	made := map[string]bool{}
	for _, c := range cases {
		made[c.maker] = true
		cause := c.cause
		if !slices.Contains(reasons, cause.reason) {
			t.Errorf("%s stops for %q, which is no PlanStopReason", c.maker, cause.reason)
		}
		told[cause.reason] = true
		if cause.text.Code != c.code {
			t.Errorf("%s: a person is told with the code %q, not %q", c.maker, cause.text.Code, c.code)
			continue
		}
		// A code of its own: of the catalogue, for a stop's text, and of
		// one reason only, so the code says which.
		entry := catalogue[cause.text.Code]
		if entry == nil || !slices.Contains(entry.Where, "PlanStop.text") || cause.text.Code == texts.CodePlanAgentFailure {
			t.Errorf("%s: %q is not a code of the catalogue for PlanStop.text", c.maker, cause.text.Code)
		}
		if other, ok := reasonOf[cause.text.Code]; ok && other != cause.reason {
			t.Errorf("the code %q is of two reasons: %s and %s", cause.text.Code, other, cause.reason)
		}
		reasonOf[cause.text.Code] = cause.reason
		// The two wordings, of the same facts.
		if strings.TrimSpace(cause.text.Text) == "" || strings.TrimSpace(cause.told) == "" {
			t.Errorf("%s (%s): a reader is told nothing: a person %q, the owner %q", c.maker, c.code, cause.text.Text, cause.told)
		}
		for _, fact := range c.facts {
			if !strings.Contains(cause.text.Text, fact) || !strings.Contains(cause.told, fact) {
				t.Errorf("%s (%s): %q is not told to both readers:\na person: %s\nthe owner: %s", c.maker, c.code, fact, cause.text.Text, cause.told)
			}
		}
		if word := texttest.TextForAnAgent(cause.text); word != "" {
			t.Errorf("%s (%s): what a person reads names a tool or a parameter (%s): %s", c.maker, c.code, word, cause.text.Text)
		}
	}
	for _, reason := range reasons {
		if !told[reason] {
			t.Errorf("no cause stops a step for %q", reason)
		}
	}
	// The owner is told how each is answered, which a person is not: the
	// check above is of something. A question and a refusal of the agent
	// are its words alone, for both.
	for _, c := range cases {
		if r := c.cause.reason; r != koewire.PlanStopReasonRounds && r != koewire.PlanStopReasonGrowth && r != koewire.PlanStopReasonOwnership {
			continue
		}
		if texttest.ForAnAgent(c.cause.told) == "" {
			t.Errorf("%s: the owner is not told how it is answered: %s", c.maker, c.cause.told)
		}
	}

	// Every function that makes a cause is above, and nothing else makes
	// one, gives a step a stop or takes it away.
	stopHands := []string{"setStop", "liftStop", "full"}
	read, err := gofiles.Walk(".", "koecode.ai/engine/internal/domain/plans", gofiles.Options{
		SkipDir: func(string) bool { return true },
		Want:    func(rel string, _ []byte) bool { return !strings.HasSuffix(rel, "_test.go") },
	}, func(file gofiles.File) {
		name := file.Rel
		for _, decl := range file.AST.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			makes := fn.Type.Results != nil && len(fn.Type.Results.List) == 1 && isIdent(fn.Type.Results.List[0].Type, "stopCause")
			// approvalStop makes none: it chooses between two of them.
			if makes && !made[fn.Name.Name] && fn.Name.Name != "approvalStop" {
				t.Errorf("%s makes a cause this test does not read (%s)", fn.Name.Name, name)
			}
			if fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CompositeLit:
					if isIdent(x.Type, "stopCause") && name != "step_stops.go" {
						t.Errorf("%s (%s) words a cause of its own: the causes are made in step_stops.go", fn.Name.Name, name)
					}
					if sel, ok := x.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "PlanStop" && fn.Name.Name != "setStop" {
						t.Errorf("%s (%s) makes a stop: setStop is the one place", fn.Name.Name, name)
					}
					// The event of a stopped step tells what its stop tells
					// the owner, read in one place.
					if isIdent(x.Type, "RunEvent") && keyOf(x, "WorkStepID") != nil && keyIs(x, "Kind", "RunBlocked") && fn.Name.Name != "stoppedEvent" {
						t.Errorf("%s (%s) makes the event of a stopped step: stoppedEvent is the one place", fn.Name.Name, name)
					}
				case *ast.AssignStmt:
					for _, lhs := range x.Lhs {
						if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "Stop" && !slices.Contains(stopHands, fn.Name.Name) {
							t.Errorf("%s (%s) changes a step's stop: setStop and liftStop are the two places", fn.Name.Name, name)
						}
					}
				}
				return true
			})
		}
	})
	if err != nil || read < 20 {
		t.Fatalf("the package's files were not read: %d, %v", read, err)
	}
}

// The catalogue of the plans made of steps is for a person: what stops a
// step, what refuses something of a step or of integrating the plan, what
// those texts nest and the alert of a stopped step. None of its phrases
// names a tool or a parameter, or says how an agent answers: every code of
// it is read here, also those no test makes a text of.
func TestNoPhraseOfAPlanOfStepsIsForAnAgent(t *testing.T) {
	model, err := koegen.Load(schemaDir)
	if err != nil {
		t.Fatal(err)
	}
	// Every plan_* and alert_plan_* phrase is read, not a handful of prefixes:
	// wherever its code sits, a phrase of the plans made of steps names no
	// tool or parameter or explains how an agent answers a stop.
	// Codes a plan made of steps shows that the old prefixes missed: the reach
	// must still cover them, so narrowing it back is caught.
	mustRead := []string{"plan_hold_not_allowed", "plan_agent_waiting", "plan_model_not_offered"}
	seen := map[string]bool{}
	read := 0
	for _, e := range model.Texts {
		if !strings.HasPrefix(e.Code, "plan_") && !strings.HasPrefix(e.Code, "alert_plan_") {
			continue
		}
		seen[e.Code] = true
		read++
		if word := texttest.TemplateForAnAgent(e.En); word != "" {
			t.Errorf("the phrase of %s says what is for an agent (%q): %s", e.Code, word, e.En)
		}
	}
	for _, code := range mustRead {
		if !seen[code] {
			t.Errorf("%s was not read: the catalogue was not found, or the reach narrowed back to a few prefixes", code)
		}
	}
	if read < 69 {
		t.Fatalf("%d phrases were read: the catalogue was not found, or its codes are named otherwise", read)
	}
}

// isIdent says the expression is the bare name.
func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// keyOf is the value the composite literal gives its field key, nil when
// it names none.
func keyOf(lit *ast.CompositeLit, key string) ast.Expr {
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok && isIdent(kv.Key, key) {
			return kv.Value
		}
	}
	return nil
}

// keyIs says the composite literal gives its field key the bare name.
func keyIs(lit *ast.CompositeLit, key, name string) bool {
	v := keyOf(lit, key)
	return v != nil && isIdent(v, name)
}

// A stop keeps what it tells each reader: its text is a person's, and what
// the plan's owner is told is kept beside it in the plan's file, only when
// the text does not say it, and goes with the stop. A stop an earlier
// engine recorded has its words in its text, and tells them.
func TestStopKeepsWhatItTellsEachReader(t *testing.T) {
	const id = "aaaaaaaa-0000-4000-8000-000000000001"
	r := &Record{Plan: koewire.Plan{ID: "aaaaaaaa-0000-4000-8000-000000000000", Number: 1, Status: koewire.PlanStatusNeedsAttention, Run: &koewire.PlanRunInfo{}, Steps: []koewire.PlanStep{
		{ID: id, Number: 1, Title: "Step", Kind: koewire.PlanStepKindWork, Mode: koewire.PlanStepModeSerial, DependsOn: []string{}, StartedAt: new(int64(1)), Checkpoint: true},
	}}}
	s := r.Step(id)
	if StopTold(r, s) != "" {
		t.Fatalf("a step that is not stopped tells %q", StopTold(r, s))
	}

	growth := stopGrowth(&growthError{asked: 4, added: 10, limit: 12})
	r.setStop(s, growth, 5)
	if s.Stop == nil || s.Stop.Reason != koewire.PlanStopReasonGrowth || s.Stop.At != 5 || s.Stop.Text.Code != texts.CodePlanStopGrowth {
		t.Fatalf("the stop: %+v", s.Stop)
	}
	if got := r.stopTold(s); got != growth.told || got == s.Stop.Text.Text {
		t.Fatalf("the owner is told %q, not %q", got, growth.told)
	}
	// It is in the plan's file, and is read back from it.
	kept := jsonfile.Clone(r)
	if got := kept.stopTold(kept.Step(id)); got != growth.told {
		t.Fatalf("read back from the plan's file, the owner is told %q", got)
	}
	// A client is sent the step with its stop's text, and nothing of what
	// the owner is told.
	sent, _ := BoardStep(r, id)
	if raw, _ := json.Marshal(sent); sent.Stop == nil || sent.Stop.Text.Code != texts.CodePlanStopGrowth || strings.Contains(string(raw), "max_added_steps") {
		t.Fatalf("the step as a client gets it: %s", raw)
	}

	r.liftStop(s)
	if s.Stop != nil || len(r.StepsPrivate) != 0 {
		t.Fatalf("lifted, the step keeps %+v, %+v", s.Stop, r.StepsPrivate)
	}

	// An agent's question is its words for both: they are kept once.
	r.setStop(s, stopQuestion("Which port?"), 6)
	if r.stepPrivate(id).Told != "" || r.stopTold(s) != "Which port?" || s.Stop.Text.Text != "Which port?" {
		t.Fatalf("a question: told %q, kept apart %q", r.stopTold(s), r.stepPrivate(id).Told)
	}
	// A stop that replaces another leaves nothing of what that one told.
	r.setStop(s, growth, 7)
	r.setStop(s, stopQuestion("Which port?"), 8)
	if r.stepPrivate(id).Told != "" || r.stopTold(s) != "Which port?" {
		t.Fatalf("a question after another stop tells %q", r.stopTold(s))
	}
	r.liftStop(s)

	// A stop recorded by an earlier engine: its text was written for the
	// plan's owner, and is what it tells.
	const old = "it is finished and is a checkpoint: it waits to be accepted before the plan goes on"
	s.Stop = &koewire.PlanStop{Reason: koewire.PlanStopReasonApproval, Text: texts.PlanAgentFailure(old), At: 3}
	if got := r.stopTold(s); got != old {
		t.Fatalf("a stop of an earlier engine tells %q", got)
	}
	if _, err := r.answerStep(id, StepAnswer{}, 9); err != nil || s.Stop != nil {
		t.Fatalf("a stop of an earlier engine is not answered: %v, %+v", err, s.Stop)
	}
}
