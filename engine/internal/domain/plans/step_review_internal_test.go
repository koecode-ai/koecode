// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// unreviewedRecord is a completed plan of n steps, each of which changed
// its repository, and none of them a review.
func unreviewedRecord(n int) *Record {
	r := &Record{Plan: koewire.Plan{ID: "plan", Number: 7, Status: koewire.PlanStatusCompleted}}
	for i := 1; i <= n; i++ {
		r.Plan.Steps = append(r.Plan.Steps, koewire.PlanStep{
			ID: fmt.Sprintf("step-%d", i), Number: int64(i), Kind: koewire.PlanStepKindWork, Title: fmt.Sprintf("Step %d", i),
			DependsOn: []string{}, StartCommit: new("base"), EndCommit: new(fmt.Sprintf("commit-%d", i)),
		})
	}
	return r
}

// The refusal to integrate an unreviewed plan names the same steps to its
// two readers: the first of them, and how many more. A plan holds up to
// MaxSteps, and a client that is given them all shows nothing of its own:
// the clients stop reading a list past a size of theirs and show the
// English the text travels with. So the list a client gets is never longer
// than the steps named and the count of the rest, which goes as a number
// each client words in its language; with few steps it is as it was.
func TestUnreviewedStepsAreNamedUpToALimitToBothReaders(t *testing.T) {
	for _, n := range []int{1, maxStepsNamed, maxStepsNamed + 1, 70, MaxSteps} {
		t.Run(fmt.Sprintf("%d steps", n), func(t *testing.T) {
			r := unreviewedRecord(n)
			if got := len(r.unreviewedSteps()); got != n {
				t.Fatalf("%d steps are unreviewed, want %d", got, n)
			}
			refusal := r.notIntegrated()
			if refusal.Detail == nil || refusal.Detail.Code != texts.CodePlanErrorUnreviewed {
				t.Fatalf("a client is told %+v, want the code %s", refusal.Detail, texts.CodePlanErrorUnreviewed)
			}
			list, _ := texttest.TextList(*refusal.Detail, "steps")
			named, more := min(n, maxStepsNamed), max(0, n-maxStepsNamed)
			want := named
			if more > 0 {
				want++
			}
			if len(list) != want {
				t.Fatalf("a client is given a list of %d, want %d (%d steps named and whether there are more)", len(list), want, named)
			}
			for i, ref := range list[:named] {
				if differs := texttest.Differs(ref, map[string]any{"number": i + 1, "title": fmt.Sprintf("Step %d", i+1)}); ref.Code != texts.CodePlanStepRef || differs != "" {
					t.Fatalf("the step %d a client is named is %s %v: %s", i+1, ref.Code, ref.Args, differs)
				}
			}
			// The tools are told the same steps and the same count.
			words := "no review covers what #1 «Step 1»"
			rest := ""
			if more > 0 {
				last := list[len(list)-1]
				if differs := texttest.Differs(last, map[string]any{"more": more}); last.Code != texts.CodePlanListMore || differs != "" {
					t.Fatalf("the rest a client is told of is %s %v, want %d more: %s", last.Code, last.Args, more, differs)
				}
				rest = fmt.Sprintf(" and %d more step", more)
				if !strings.Contains(refusal.Detail.Text, fmt.Sprintf("“Step %d”, %d more. ", named, more)) {
					t.Fatalf("the English a client falls back to does not count the rest: %s", refusal.Detail.Text)
				}
			}
			lastNamed := fmt.Sprintf("#%d «Step %d»", named, named)
			if !strings.Contains(refusal.Message, words) || !strings.Contains(refusal.Message, lastNamed+rest) ||
				strings.Contains(refusal.Message, fmt.Sprintf("#%d «", named+1)) {
				t.Fatalf("the tools are told %q, want the first %d steps%s", refusal.Message, named, rest)
			}
			// Which steps they are, every one, the plan is sent with.
			sent := r.Plan
			listSteps(r, &sent, nil, nil)
			if len(sent.UnreviewedSteps) != n {
				t.Fatalf("the plan is sent with %d unreviewed steps, want %d", len(sent.UnreviewedSteps), n)
			}
		})
	}
}
