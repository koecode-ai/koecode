// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// spent is the exit of an agent that ran for ms milliseconds on model and
// told its tokens: in read and not cached, out written, and cached read
// from its cache.
func spent(ms, in, out, cached int64, model string) provider.PrintExit {
	return provider.PrintExit{
		Usage:  koewire.AgentUsage{WallClockMs: ms, Turns: 3, InputTokens: in + cached, OutputTokens: out, Models: []string{model}},
		Tokens: &provider.PrintTokens{Input: in, Output: out, CacheRead: cached, Unknown: provider.CountCacheWrite},
	}
}

// took is what step number of the plan took, as get_plan and the plan's
// document say it.
func (f *stepFixture) took(t *testing.T, planID string, number int64) string {
	t.Helper()
	rec := f.get(t, planID)
	board := plans.Board(&rec)
	for i := range board.Steps {
		if s := &board.Steps[i]; s.Number == number {
			return rec.TookLine(s, s.Metrics)
		}
	}
	t.Fatalf("no step #%d", number)
	return ""
}

// Each step an agent does keeps what it took: the agents launched for it,
// a relaunch after a cut-off too, the agent that did it, their time, and
// their tokens as each agent told them. An agent that told none adds
// none: the step says how many told, and a step whose agents told nothing
// says so instead of none spent. The plan carries their sum, the same
// after a restart of the engine, which counts nothing again and loses
// nothing; plan_status says it in one line.
func TestStepKeepsWhatItTook(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "One"}, {Title: "Two"}, {Title: "Three"}}).Plan.ID
	// The first agent of #1 is cut off before it tells its tokens: its
	// time counts, its tokens are not known.
	first := f.agent(t, 1)
	if got := f.took(t, planID, 1); got != "1 agent (claude_code)" {
		t.Fatalf("a step whose first agent runs: %q", got)
	}
	f.exit(t, first.ID, provider.PrintExit{Failure: "the time limit was reached", Usage: koewire.AgentUsage{WallClockMs: 61_000, Turns: 1, Models: []string{"opus"}}})
	if got := f.took(t, planID, 1); got != "2 agents (claude_code; model opus), 1m 1s of agent time, 1 turn (told by 1 of 2 agents); tokens: not told by its agents" {
		t.Fatalf("after a cut-off: %q", got)
	}
	// The relaunched one tells them.
	second := f.agent(t, 1)
	write(t, filepath.Join(second.Dir, "one.txt"), "one\n")
	if err := f.finish(t, 1, handoff("step 1")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, second.ID, spent(30_000, 1_200, 340, 56_000, "opus"))
	const one = "2 agents (claude_code; model opus), 1m 31s of agent time, 4 turns; " +
		"tokens (told by 1 of 2 agents): 1,200 input, 340 output, 56,000 read from cache, written to cache not told"
	if got := f.took(t, planID, 1); got != one {
		t.Fatalf("a step done by its second agent:\n%s", got)
	}
	m := f.step(t, planID, 1).Metrics
	if m == nil || m.Agents != 2 || text(m.Agent) != "claude_code" || m.Tokens == nil || m.Tokens.Agents != 1 || deref(m.Tokens.Input) != 1_200 ||
		deref(m.Tokens.Output) != 340 || deref(m.Tokens.CacheRead) != 56_000 || m.Tokens.CacheWrite != nil || m.Round != nil || m.Rounds != nil {
		t.Fatalf("what the plan keeps of the step: %s", mustJSON(t, f.step(t, planID, 1)))
	}

	// A restart of the engine while #2 runs: nothing of #1 is lost or
	// counted again, and the agent launched again for #2 is one more.
	f.agent(t, 2)
	f.restartEngine(t)
	if got := f.took(t, planID, 1); got != one {
		t.Fatalf("after a restart:\n%s", got)
	}
	again := f.agent(t, 2)
	write(t, filepath.Join(again.Dir, "two.txt"), "two\n")
	if err := f.finish(t, 2, handoff("step 2")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, again.ID, spent(10_000, 800, 60, 4_000, "sonnet"))
	if got := f.took(t, planID, 2); got != "2 agents (claude_code; model sonnet), 10s of agent time, 3 turns (told by 1 of 2 agents); "+
		"tokens (told by 1 of 2 agents): 800 input, 60 output, 4,000 read from cache, written to cache not told" {
		t.Fatalf("a step whose agent the restart cut:\n%s", got)
	}

	// The plan's sum, as it is sent and as plan_status says it: the agent
	// of #3, which runs by now, is one of its five.
	rec := f.get(t, planID)
	sp := plans.Board(&rec).Spend
	if sp == nil || sp.Agents != 5 || sp.Usage == nil || sp.Usage.WallClockMs != 101_000 || sp.Usage.Turns != 7 || sp.Usage.InputTokens != 62_000 ||
		sp.Tokens == nil || sp.Tokens.Agents != 2 || deref(sp.Tokens.Input) != 2_000 || deref(sp.Tokens.Output) != 400 ||
		deref(sp.Tokens.CacheRead) != 60_000 || sp.Tokens.CacheWrite != nil {
		t.Fatalf("the plan's sum: %s", mustJSON(t, sp))
	}
	if rec.Plan.Spend != nil {
		t.Errorf("the plan keeps its sum, which is derived: %s", mustJSON(t, rec.Plan.Spend))
	}
	has(t, "plan_status", f.status(t, planID), "Spent so far: 5 agents (models opus, sonnet), 1m 41s of agent time, 7 turns (told by 3 of 5 agents); "+
		"tokens (told by 2 of 5 agents): 2,000 input, 400 output, 60,000 read from cache, written to cache not told (get_plan gives each step's).")

	// An agent that ends having told nothing spent adds nothing; a step no
	// agent was launched for has nothing to say.
	f.do(t, 3, "three.txt")
	if got := f.took(t, planID, 3); got != "1 agent (claude_code)" {
		t.Errorf("a step whose agent told nothing: %q", got)
	}
	f.completed(t, planID)
	if got := new(f.get(t, planID)).SpendLine(); got != "5 agents (models opus, sonnet), 1m 41s of agent time, 7 turns (told by 3 of 5 agents); "+
		"tokens (told by 2 of 5 agents): 2,000 input, 400 output, 60,000 read from cache, written to cache not told" {
		t.Errorf("the sum of the plan once it is over:\n%s", got)
	}
}

// A review step keeps its round and what it found, and the step whose
// contract it judges the corrections it needed: none when its first review
// found nothing blocking, one for each correction the engine added. They
// are read from the tree when the plan is sent, and the plan keeps none of
// them.
func TestReviewedStepKeepsItsRoundsOfCorrections(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, reviewPlan()).Plan.ID
	f.do(t, 2, "build.txt")
	if got := f.took(t, planID, 1); got != "" {
		t.Errorf("a block no review judged yet: %q", got)
	}
	if got := f.took(t, planID, 3); got != "round 1; 1 agent (claude_code)" {
		t.Errorf("a review that runs: %q", got)
	}
	// Its review finds something to correct: the engine adds the
	// correction (#5) and its review (#6).
	reviewer := f.agent(t, 3)
	if err := f.finish(t, 3, verdict(blocking("thing.go returns nil"), finding(koewire.PlanFindingKindNote, "a name could be better"),
		finding(koewire.PlanFindingKindPreexisting, "old.go has no tests"))); err != nil {
		t.Fatal(err)
	}
	f.exit(t, reviewer.ID, spent(20_000, 500, 90, 7_000, "opus"))
	if got := f.took(t, planID, 3); got != "round 1; 1 agent (claude_code; model opus), 20s of agent time, 3 turns; "+
		"tokens: 500 input, 90 output, 7,000 read from cache, written to cache not told" {
		t.Errorf("a review with blocking findings:\n%s", got)
	}
	if got := f.took(t, planID, 1); got != "1 round of corrections" {
		t.Errorf("a block whose review asked for a correction: %q", got)
	}
	if got := f.took(t, planID, 6); got != "" {
		t.Errorf("the review of a correction, before it runs: %q", got)
	}
	rec := f.get(t, planID)
	if m := plans.MetricsOf(&rec.Plan)(rec.Step(f.step(t, planID, 6).ID)); m == nil || deref(m.Round) != 2 || m.Findings != nil || m.Agents != 0 {
		t.Errorf("the review of a correction as it is sent, before it runs: %s", mustJSON(t, m))
	}
	if m := plans.MetricsOf(&rec.Plan)(rec.Step(f.step(t, planID, 3).ID)); m == nil || deref(m.Round) != 1 || m.Findings == nil ||
		*m.Findings != (koewire.PlanFindingCounts{Blocking: 1, Notes: 1, Preexisting: 1}) {
		t.Errorf("the review with findings as it is sent: %s", mustJSON(t, m))
	}
	f.do(t, 5, "fix.txt")
	f.judges(t, 6)
	if got := f.took(t, planID, 6); got != "round 2; 1 agent (claude_code)" {
		t.Errorf("the review of a correction that passes: %q", got)
	}
	// The restart cuts the agent of #4, which is launched again: one more.
	f.restartEngine(t)
	if got := f.took(t, planID, 1); got != "1 round of corrections" {
		t.Errorf("the block after a restart: %q", got)
	}
	rec = f.get(t, planID)
	board := plans.Board(&rec)
	if m := board.Steps[0].Metrics; m == nil || m.Agents != 0 || deref(m.Rounds) != 1 || m.Round != nil {
		t.Errorf("the block as it is sent: %s", mustJSON(t, board.Steps[0]))
	}
	if m := f.step(t, planID, 3).Metrics; m == nil || m.Round != nil || m.Findings != nil || m.Rounds != nil || m.Agents != 1 {
		t.Errorf("the plan keeps what is derived of a review: %s", mustJSON(t, m))
	}
	if m := f.step(t, planID, 1).Metrics; m != nil {
		t.Errorf("the plan keeps what is derived of a block: %s", mustJSON(t, m))
	}
	has(t, "plan_status", f.status(t, planID), "Spent so far: 6 agents (model opus), 20s of agent time, 3 turns (told by 1 of 6 agents); "+
		"tokens (told by 1 of 6 agents): 500 input, 90 output, 7,000 read from cache, written to cache not told; 1 round of corrections in 1 reviewed step")

	// A block whose first review passes needed none.
	g := newStepFixture(t)
	passed := g.launch(t, reviewPlan()).Plan.ID
	g.do(t, 2, "build.txt")
	g.judges(t, 3)
	if got := g.took(t, passed, 1); got != "no correction needed" {
		t.Errorf("a block whose first review passed: %q", got)
	}
}

// Missing tokens and a report with all counts unknown both leave the
// step and the plan without token totals. Missing turns are not zero.
func TestWhatAnAgentDidNotTellIsNotSaidAsNone(t *testing.T) {
	for _, c := range []struct {
		name string
		exit provider.PrintExit
		time string
	}{
		{"no usage counts", provider.PrintExit{Usage: koewire.AgentUsage{WallClockMs: 9_000}}, "9s of agent time, turns not told"},
		{"all tokens unknown", provider.PrintExit{Usage: koewire.AgentUsage{WallClockMs: 1_000, Turns: 2}, Tokens: &provider.PrintTokens{Unknown: provider.CountsAll}}, "1s of agent time, 2 turns"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newStepFixture(t)
			planID := f.launch(t, []plans.StepInput{{Title: "One"}}).Plan.ID
			f.spends(t, 1, "one.txt", c.exit)
			want := c.time + "; tokens: not told by its agent"
			one := "1 agent (claude_code), " + want
			if got := f.took(t, planID, 1); got != one {
				t.Errorf("step: %s", got)
			}
			rec := f.completed(t, planID)
			if got := rec.SpendLine(); got != "1 agent, "+want {
				t.Errorf("plan: %s", got)
			}
			if m := rec.Plan.Steps[0].Metrics; m == nil || m.Tokens != nil {
				t.Errorf("what the plan keeps of the step: %s", mustJSON(t, m))
			}
			if sp := plans.Board(&rec).Spend; sp == nil || sp.Tokens != nil {
				t.Errorf("the plan's sum: %s", mustJSON(t, sp))
			}
			has(t, "the plan's document", f.document(t, planID), "- What it took: "+one)
			lacks(t, "the plan's document", f.document(t, planID), "0 turns")
		})
	}
}

// Turns that are of some of a step's agents say of how many, as its
// tokens do. A step two agents did, the first of which was cut off before
// it told its turns, keeps the turns of the second alone: its words said
// «3 turns» of two agents, as if they were of both. The same with an agent
// the engine's stop killed, whose end nobody read. They say how many of
// them told theirs, in the step and in the plan's sum, in the plan's
// document and after a restart of the engine; a step every one of whose
// agents told them says nothing more.
func TestTurnsOfSomeAgentsSayOfHowMany(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "One"}, {Title: "Two"}, {Title: "Three"}}).Plan.ID
	f.exit(t, f.agent(t, 1).ID, provider.PrintExit{Failure: "the time limit was reached", Usage: koewire.AgentUsage{WallClockMs: 30_000}})
	if got := f.took(t, planID, 1); got != "2 agents (claude_code), 30s of agent time, turns not told; tokens: not told by its agents" {
		t.Errorf("a step whose one agent that ended told no turn:\n%s", got)
	}
	closes := func(number int64, ms int64) {
		t.Helper()
		j := f.agent(t, number)
		write(t, filepath.Join(j.Dir, fmt.Sprintf("%d.txt", number)), "done\n")
		if err := f.finish(t, number, handoff(fmt.Sprintf("step %d", number))); err != nil {
			t.Fatal(err)
		}
		f.exit(t, j.ID, spent(ms, 10, 1, 5, "opus"))
	}
	closes(1, 1_000)
	const one = "2 agents (claude_code; model opus), 31s of agent time, 3 turns (told by 1 of 2 agents); " +
		"tokens (told by 1 of 2 agents): 10 input, 1 output, 5 read from cache, written to cache not told"
	if got := f.took(t, planID, 1); got != one {
		t.Errorf("a step one of whose two agents told its turns:\n%s", got)
	}
	// The engine's stop kills the agent of #2, which told nothing.
	f.restartEngine(t)
	if got := f.took(t, planID, 1); got != one {
		t.Errorf("the same step after a restart of the engine:\n%s", got)
	}
	closes(2, 2_000)
	const two = "2 agents (claude_code; model opus), 2s of agent time, 3 turns (told by 1 of 2 agents); " +
		"tokens (told by 1 of 2 agents): 10 input, 1 output, 5 read from cache, written to cache not told"
	if got := f.took(t, planID, 2); got != two {
		t.Errorf("a step one of whose agents the engine's stop killed:\n%s", got)
	}
	closes(3, 3_000)
	const three = "1 agent (claude_code; model opus), 3s of agent time, 3 turns; tokens: 10 input, 1 output, 5 read from cache, written to cache not told"
	if got := f.took(t, planID, 3); got != three {
		t.Errorf("a step whose one agent told its turns:\n%s", got)
	}
	rec := f.completed(t, planID)
	const sum = "5 agents (model opus), 36s of agent time, 9 turns (told by 3 of 5 agents); " +
		"tokens (told by 3 of 5 agents): 30 input, 3 output, 15 read from cache, written to cache not told"
	if got := rec.SpendLine(); got != sum {
		t.Errorf("the sum of the plan:\n%s", got)
	}
	has(t, "the plan's document", f.document(t, planID), "- What it took: "+one, "- What it took: "+two, "- What it took: "+three, "- Spent so far: "+sum)
}

// A step whose derived metrics change travels in plan.upsert, though
// nothing of what the plan keeps of it changed. A review gives its
// verdict: the step whose contract it judged has, from then, the rounds of
// corrections it needed, none so far, and is sent with the review, its
// status the one it had.
func TestStepWhoseDerivedMetricsChangeIsSent(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, reviewPlan()).Plan.ID
	f.do(t, 2, "build.txt")
	f.agent(t, 3)
	before := f.get(t, planID)
	if m := plans.Board(&before).Steps[0].Metrics; m != nil && m.Rounds != nil {
		t.Fatalf("the block before its review gave a verdict: %s", mustJSON(t, m))
	}
	f.pub.Take()
	if err := f.finish(t, 3, verdict()); err != nil {
		t.Fatal(err)
	}
	sent := map[int64]koewire.PlanStep{}
	for _, ev := range f.pub.Take() {
		if up, ok := ev.Frame.(*koewire.PlanUpsert); ok {
			for _, s := range up.Plan.Steps {
				sent[s.Number] = s
			}
		}
	}
	block, ok := sent[1]
	if !ok || block.Metrics == nil || block.Metrics.Rounds == nil || *block.Metrics.Rounds != 0 || block.Status == nil || *block.Status != koewire.PlanStepStatusRunning {
		t.Fatalf("the block in the plan.upsert of its review's verdict: sent %v, %s", ok, mustJSON(t, block))
	}
	after := f.get(t, planID)
	if !reflect.DeepEqual(before.Plan.Steps[0], after.Plan.Steps[0]) {
		t.Errorf("the plan keeps another block after the verdict:\n%s\nwas:\n%s", mustJSON(t, after.Plan.Steps[0]), mustJSON(t, before.Plan.Steps[0]))
	}
	if review, ok := sent[3]; !ok || review.Metrics == nil || review.Metrics.Findings == nil || deref(review.Metrics.Round) != 1 {
		t.Errorf("the review in that plan.upsert: sent %v, %s", ok, mustJSON(t, review))
	}
}

// A count that is of some of the agents alone says of how many. Two agents
// of a step tell their tokens, and one of them alone what it wrote to its
// cache: that count is not given as the step's, it is said to be of 1 of
// the 2. With an agent that told nothing beside them, each is said of the
// ones that told any. The plan's sum says the same, and so do the plan's
// document and all of it after a restart of the engine; the tokens as
// KoeWire carries them are the sums they were.
func TestCountOfSomeOfTheAgentsSaysOfHowMany(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "One"}, {Title: "Two"}}).Plan.ID
	// The first agent of #1 is cut off having told the four counts; the
	// second tells no cache write.
	f.exit(t, f.agent(t, 1).ID, provider.PrintExit{Failure: "the time limit was reached", Usage: koewire.AgentUsage{WallClockMs: 1_000, Turns: 1},
		Tokens: &provider.PrintTokens{Input: 10, Output: 1, CacheRead: 5, CacheWrite: 700}})
	second := f.agent(t, 1)
	write(t, filepath.Join(second.Dir, "one.txt"), "one\n")
	if err := f.finish(t, 1, handoff("step 1")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, second.ID, spent(1_000, 10, 1, 5, "opus"))
	const one = "2 agents (claude_code; model opus), 2s of agent time, 4 turns; " +
		"tokens: 20 input, 2 output, 10 read from cache, 700 written to cache (told by 1 of 2 agents)"
	if got := f.took(t, planID, 1); got != one {
		t.Fatalf("a step one of whose two agents told its cache writes:\n%s", got)
	}
	if tk := f.step(t, planID, 1).Metrics.Tokens; tk.Agents != 2 || deref(tk.Input) != 20 || deref(tk.CacheWrite) != 700 {
		t.Errorf("its tokens as they are sent: %s", mustJSON(t, tk))
	}
	// #2: one agent that tells nothing, one that tells only what it read
	// and wrote, and one that tells the four.
	f.exit(t, f.agent(t, 2).ID, provider.PrintExit{Failure: "the time limit was reached", Usage: koewire.AgentUsage{WallClockMs: 1_000}})
	f.restartEngine(t)
	f.exit(t, f.agent(t, 2).ID, provider.PrintExit{Failure: provider.FailureCancelled, Usage: koewire.AgentUsage{WallClockMs: 1_000, Turns: 1},
		Tokens: &provider.PrintTokens{Input: 3, Output: 2, Unknown: provider.CountCacheRead | provider.CountCacheWrite}})
	f.answer(t, planID, "2", "Once more.")
	third := f.agent(t, 2)
	write(t, filepath.Join(third.Dir, "two.txt"), "two\n")
	if err := f.finish(t, 2, handoff("step 2")); err != nil {
		t.Fatal(err)
	}
	f.exit(t, third.ID, provider.PrintExit{Usage: koewire.AgentUsage{WallClockMs: 1_000, Turns: 1},
		Tokens: &provider.PrintTokens{Input: 4, Output: 4, CacheRead: 40, CacheWrite: 400}})
	two := f.took(t, planID, 2)
	has(t, "a step two of whose agents told some of their tokens", two, "tokens (told by 2 of ",
		"): 7 input, 6 output, 40 read from cache (by 1 of those 2), 400 written to cache (by 1 of those 2)")
	f.completed(t, planID)
	f.restartEngine(t)
	if got := f.took(t, planID, 1); got != one {
		t.Errorf("after a restart:\n%s", got)
	}
	sum := new(f.get(t, planID)).SpendLine()
	has(t, "the plan's sum", sum, "): 27 input, 8 output, 50 read from cache (by 3 of those 4), 1,100 written to cache (by 2 of those 4)")
	has(t, "plan_status", f.status(t, planID), "Spent so far: "+sum)
	has(t, "the plan's document", f.document(t, planID), "- What it took: "+one, "- What it took: "+two, "- Spent so far: "+sum)
}

// The agents of a step are counted at their launch, not at their start: a
// launch whose agent cannot be run is one of them, with nothing spent.
func TestLaunchWhoseAgentNeverStartedCountsAsAnAgent(t *testing.T) {
	f := newStepFixture(t)
	f.runner.fail = fmt.Errorf("spawn: %w", provider.ErrCannotRun)
	planID := f.launch(t, []plans.StepInput{{Title: "Only"}}).Plan.ID
	f.runs.Wait()
	s := f.step(t, planID, 1)
	if s.Stop == nil || s.Metrics == nil || s.Metrics.Agents != 1 || s.Metrics.Tokens != nil || s.Usage != nil {
		t.Fatalf("a step whose agent cannot be run: %s", mustJSON(t, s))
	}
	if got := f.took(t, planID, 1); got != "1 agent (claude_code)" {
		t.Errorf("what it took: %q", got)
	}
}

// An agent the engine's shutdown kills counts like any other: what its
// exit carries, its time and the tokens it had told, is added once, and
// the restart, which launches another agent for the step, counts nothing
// of it again.
func TestAgentTheShutdownKilledAddsWhatItsExitCarriesOnce(t *testing.T) {
	f := newStepFixture(t)
	planID := f.launch(t, []plans.StepInput{{Title: "One"}}).Plan.ID
	f.runs.Stop()
	ended := make(chan bool, 1)
	go func() { ended <- f.runs.WaitAgentEnds(t.Context()) }()
	select {
	case <-ended:
		t.Fatal("shutdown returned before the exit")
	case <-time.After(100 * time.Millisecond):
	}
	killed := spent(40_000, 100, 20, 3_000, "opus")
	killed.Failure = provider.FailureCancelled
	f.runner.exit(t, f.agent(t, 1).ID, killed)
	select {
	case ok := <-ended:
		if !ok {
			t.Error("shutdown did not wait for the exit")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown still waiting after the exit")
	}
	f.runs.Wait()
	const one = "1 agent (claude_code; model opus), 40s of agent time, 3 turns; tokens: 100 input, 20 output, 3,000 read from cache, " +
		"written to cache not told"
	if got := f.took(t, planID, 1); got != one {
		t.Fatalf("a step whose agent the shutdown killed:\n%s", got)
	}
	f.reopen(t)
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: fakeProjects{projA: {ID: projA, Name: "Alpha", RootDirectory: &f.root}}})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	f.restart(t)
	if got := f.took(t, planID, 1); got != "2 agents (claude_code; model opus), 40s of agent time, 3 turns (told by 1 of 2 agents); "+
		"tokens (told by 1 of 2 agents): 100 input, 20 output, 3,000 read from cache, written to cache not told" {
		t.Fatalf("after the restart:\n%s", got)
	}
}

// spends is the whole of an agent that does its step, as do is, and ends
// telling what it spent.
func (f *stepFixture) spends(t *testing.T, number int64, file string, exit provider.PrintExit) {
	t.Helper()
	j := f.agent(t, number)
	write(t, filepath.Join(j.Dir, file), file+"\n")
	if err := f.finish(t, number, handoff(fmt.Sprintf("step %d", number))); err != nil {
		t.Fatalf("finish_step of #%d: %v", number, err)
	}
	f.exit(t, j.ID, exit)
}

// spendCounts are the numbers of a sum: its agents, their time, turns and
// tokens, and the tokens as each agent split them. None of a nil one, the
// sum of steps no agent was launched for.
func spendCounts(sp *koewire.PlanSpend) (out [9]int64) {
	if sp == nil {
		return out
	}
	out[0] = sp.Agents
	if u := sp.Usage; u != nil {
		out[1], out[2], out[3], out[4] = u.WallClockMs, u.Turns, u.InputTokens, u.OutputTokens
	}
	if tk := sp.Tokens; tk != nil {
		out[5], out[6], out[7], out[8] = tk.Agents, deref(tk.Input), deref(tk.Output), deref(tk.CacheRead)
	}
	return out
}

// The plan's sum is told split by the `template` of its steps: one group
// per label, in the order the plan first has it, and a last one for the
// steps with no label. A step counts by its own label: the correction and
// the review the engine adds carry the label of the review they come
// from. Each step is in one group, so the groups add up to the plan's sum,
// in what its agents spent and in its rounds of corrections. The plan's
// document says the groups under the sum; a plan whose steps have no label
// has no groups.
func TestPlanSumIsSplitByTemplate(t *testing.T) {
	f := newStepFixture(t)
	steps := reviewPlan()
	steps[0].Template, steps[0].Steps[0].Template, steps[0].Steps[1].Template = "software-light", "software-light", "software-light"
	steps = append(steps[:1], plans.StepInput{Title: "Notes", Template: "research"}, plans.StepInput{Title: "Loose"})
	planID := f.launch(t, steps).Plan.ID
	if got := new(f.get(t, planID)).SpendByTemplate(); len(got) != 1 || got[0].Template != "software-light" || got[0].Spend.Agents != 1 {
		t.Fatalf("with one agent launched: %s", mustJSON(t, got))
	}
	f.spends(t, 2, "build.txt", spent(30_000, 1_000, 100, 5_000, "opus"))
	// Its review asks for a correction: #6 and its review #7, which the
	// engine adds with the review's label.
	reviewer := f.agent(t, 3)
	if err := f.finish(t, 3, verdict(blocking("thing.go returns nil"))); err != nil {
		t.Fatal(err)
	}
	f.exit(t, reviewer.ID, spent(20_000, 500, 90, 7_000, "opus"))
	f.spends(t, 6, "fix.txt", spent(10_000, 200, 20, 1_000, "sonnet"))
	f.judges(t, 7)
	f.spends(t, 4, "notes.txt", spent(5_000, 100, 10, 500, "haiku"))
	f.do(t, 5, "loose.txt")
	rec := f.completed(t, planID)
	for _, number := range []int64{6, 7} {
		if s := f.step(t, planID, number); text(s.Template) != "software-light" {
			t.Errorf("%s has the template %q, want its review's", plans.StepName(&s), text(s.Template))
		}
	}

	groups := rec.SpendByTemplate()
	lines := map[string]string{
		"software-light": "4 agents (models opus, sonnet), 1m 0s of agent time, 9 turns (told by 3 of 4 agents); " +
			"tokens (told by 3 of 4 agents): 1,700 input, 210 output, 13,000 read from cache, written to cache not told; " +
			"1 round of corrections in 1 reviewed step",
		"research": "1 agent (model haiku), 5s of agent time, 3 turns; tokens: 100 input, 10 output, 500 read from cache, written to cache not told",
		// Its one agent ended having told nothing of what it spent.
		"": "1 agent",
	}
	var order []string
	var sum [9]int64
	for _, g := range groups {
		order = append(order, g.Template)
		if g.Line != lines[g.Template] {
			t.Errorf("the group %q:\n%s\nwant:\n%s", g.Template, g.Line, lines[g.Template])
		}
		for i, n := range spendCounts(g.Spend) {
			sum[i] += n
		}
	}
	if !slices.Equal(order, []string{"software-light", "research", ""}) {
		t.Fatalf("the groups %q, want software-light, research and the steps with no label", order)
	}
	total := plans.Spend(&rec.Plan)
	if sum != spendCounts(total) || total.Agents != 6 {
		t.Errorf("the groups add up to %v, and the plan's sum is %v", sum, spendCounts(total))
	}
	if total.Usage.WallClockMs != 65_000 || deref(total.Tokens.Input) != 1_800 {
		t.Errorf("the plan's sum: %s", mustJSON(t, total))
	}
	has(t, "the plan's sum", rec.SpendLine(), "6 agents (models opus, sonnet, haiku), 1m 5s of agent time", "1 round of corrections in 1 reviewed step")
	has(t, "the plan's document", f.document(t, planID), "- Spent so far: "+rec.SpendLine(), "- Of what was spent, by the template of its steps:\n"+
		"  - «software-light»: "+lines["software-light"]+"\n  - «research»: "+lines["research"]+"\n  - steps with no template: "+lines[""]+"\n")
	lacks(t, "plan_status", f.status(t, planID), "by the template")

	// A plan whose steps have no label has nothing to split by.
	g := newStepFixture(t)
	plain := g.launch(t, reviewPlan()).Plan.ID
	g.spends(t, 2, "build.txt", spent(30_000, 1_000, 100, 5_000, "opus"))
	if got := new(g.get(t, plain)).SpendByTemplate(); got != nil {
		t.Errorf("the groups of a plan with no label: %s", mustJSON(t, got))
	}
	lacks(t, "the document of a plan with no label", g.document(t, plain), "by the template")
}

// The groups of the plan's sum add up to it in everything it has, the
// rounds of corrections too, however the labels are spread over a reviewed
// block and the steps it holds: the same on all, none on the block, none
// on its steps. The corrections a block needed are kept in the block,
// which no agent is launched for, so the group of its label is given by
// its reviewed step alone when that label is of nothing else.
func TestGroupsOfThePlanSumAddUpHoweverTheLabelsAreSpread(t *testing.T) {
	const label = "software-light"
	// What each spread leaves of the group with the block and of the one
	// with its steps, in the order the groups are given.
	spreads := []struct {
		name            string
		block, children string
		order           []string
		lines           map[string]string
	}{
		{"the same on the block and on its steps", label, label, []string{label}, map[string]string{
			label: "4 agents (models opus, sonnet), 1m 0s of agent time, 12 turns; " +
				"tokens: 1,800 input, 220 output, 13,500 read from cache, written to cache not told; 1 round of corrections in 1 reviewed step",
		}},
		{"none on the block", "", label, []string{label, ""}, map[string]string{
			label: "4 agents (models opus, sonnet), 1m 0s of agent time, 12 turns; " +
				"tokens: 1,800 input, 220 output, 13,500 read from cache, written to cache not told",
			"": "1 round of corrections in 1 reviewed step",
		}},
		{"none on its steps", label, "", []string{label, ""}, map[string]string{
			label: "1 round of corrections in 1 reviewed step",
			"": "4 agents (models opus, sonnet), 1m 0s of agent time, 12 turns; " +
				"tokens: 1,800 input, 220 output, 13,500 read from cache, written to cache not told",
		}},
	}
	for _, spread := range spreads {
		t.Run(spread.name, func(t *testing.T) {
			f := newStepFixture(t)
			steps := reviewPlan()[:1]
			steps[0].Template, steps[0].Steps[0].Template, steps[0].Steps[1].Template = spread.block, spread.children, spread.children
			planID := f.launch(t, steps).Plan.ID
			f.spends(t, 2, "build.txt", spent(30_000, 1_000, 100, 5_000, "opus"))
			// Its review asks for a correction, #4, with its review #5.
			reviewer := f.agent(t, 3)
			if err := f.finish(t, 3, verdict(blocking("thing.go returns nil"))); err != nil {
				t.Fatal(err)
			}
			f.exit(t, reviewer.ID, spent(20_000, 500, 90, 7_000, "opus"))
			f.spends(t, 4, "fix.txt", spent(5_000, 200, 20, 1_000, "sonnet"))
			again := f.agent(t, 5)
			if err := f.finish(t, 5, verdict()); err != nil {
				t.Fatal(err)
			}
			f.exit(t, again.ID, spent(5_000, 100, 10, 500, "opus"))
			rec := f.completed(t, planID)

			// The plan's own: its sum, and the corrections its reviewed
			// steps needed, read from what each step took.
			total := plans.Spend(&rec.Plan)
			var reviewed, rounds int64
			metrics := plans.MetricsOf(&rec.Plan)
			for i := range rec.Plan.Steps {
				if m := metrics(&rec.Plan.Steps[i]); m != nil && m.Rounds != nil {
					reviewed, rounds = reviewed+1, rounds+*m.Rounds
				}
			}
			if total == nil || total.Agents != 4 || reviewed != 1 || rounds != 1 {
				t.Fatalf("the plan: %s, %d rounds in %d reviewed steps; want 4 agents and 1 round in 1", mustJSON(t, total), rounds, reviewed)
			}

			var order []string
			var sum [9]int64
			var groupReviewed, groupRounds int64
			for _, g := range rec.SpendByTemplate() {
				order = append(order, g.Template)
				if g.Line != spread.lines[g.Template] {
					t.Errorf("the group %q:\n%s\nwant:\n%s", g.Template, g.Line, spread.lines[g.Template])
				}
				for i, n := range spendCounts(g.Spend) {
					sum[i] += n
				}
				groupReviewed, groupRounds = groupReviewed+g.Reviewed, groupRounds+g.Rounds
			}
			if !slices.Equal(order, spread.order) {
				t.Fatalf("the groups %q, want %q", order, spread.order)
			}
			if sum != spendCounts(total) {
				t.Errorf("the groups add up to %v, and the plan's sum is %v", sum, spendCounts(total))
			}
			if groupReviewed != reviewed || groupRounds != rounds {
				t.Errorf("the groups add up to %d rounds in %d reviewed steps, and the plan has %d in %d", groupRounds, groupReviewed, rounds, reviewed)
			}
			has(t, "the plan's sum", rec.SpendLine(), "4 agents (models opus, sonnet), 1m 0s of agent time", "; 1 round of corrections in 1 reviewed step")
			// The document says every group, the one of a reviewed step
			// alone too.
			for _, name := range spread.order {
				title := "steps with no template"
				if name != "" {
					title = "«" + name + "»"
				}
				has(t, "the plan's document", f.document(t, planID), "  - "+title+": "+spread.lines[name]+"\n")
			}
		})
	}
}
