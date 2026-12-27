// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// What a step took: the agents it
// needed, what they spent and the agent that did it, and, read from the
// tree, the round of a review, what it found and the corrections a
// reviewed step needed. Everything is kept in the plan's record, in the
// step itself (PlanStep.usage, PlanStep.metrics), from two signals alone:
// what the engine does (it launches an agent, it times it) and what an
// agent tells by a structured path of its output (provider.PrintExit).
// Nothing is worked out: what no agent told is absent, and is said so.
//
// The plan's sum (Spend) is told and limits nothing: no plan is stopped
// for what it spends. The words of all of it are the ones here, for
// get_plan, plan_status and the plan's document alike.

// stepLaunched counts one more agent launched for the step id, and keeps
// what it is launched with (PlanStep.launch). It has told no turn yet
// (Untold.Turns).
func (r *Record) stepLaunched(id string, launch koewire.PlanStepLaunch) {
	s := r.Step(id)
	m := koewire.PlanStepMetrics{}
	if s.Metrics != nil {
		m = *s.Metrics
	}
	m.Agents++
	m.Agent = &launch.Agent
	s.Metrics, s.Launch = &m, &launch
	r.setStepPrivate(id, func(sp *StepPrivate) { sp.Untold.Turns++ })
}

// addStepSpend adds what an agent of the step spent: its usage, and its
// tokens as it split them when it told them, with what it left untold
// (StepPrivate.Untold): the counts of its tokens, and its turns, which it
// is no longer one of those that did not tell once it tells them.
func (r *Record) addStepSpend(id string, exit provider.PrintExit) {
	s := r.Step(id)
	if s == nil {
		return
	}
	u := exit.Usage
	if s.Usage != nil {
		u = AddUsage(*s.Usage, u)
	}
	s.Usage = &u
	told := toldTokens(exit.Tokens)
	if told != nil {
		m := koewire.PlanStepMetrics{}
		if s.Metrics != nil {
			m = *s.Metrics
		}
		m.Tokens = addTokens(m.Tokens, told)
		s.Metrics = &m
	}
	r.setStepPrivate(id, func(sp *StepPrivate) {
		if told != nil {
			sp.Untold = sp.Untold.plus(untoldOf(told))
		}
		if exit.Usage.Turns > 0 && sp.Untold.Turns > 0 {
			sp.Untold.Turns--
		}
	})
}

// tokenCounts are the counts of a PlanTokens, in the order they are said:
// what each is called, the count an agent's exit marks as unknown, and
// where it is in the tokens and in the counts left untold.
var tokenCounts = []struct {
	what    string
	unknown provider.UsageCounts
	told    func(*provider.PrintTokens) int64
	in      func(*koewire.PlanTokens) **int64
	untold  func(*Untold) *int64
}{
	{"input", provider.CountInput, func(t *provider.PrintTokens) int64 { return t.Input },
		func(t *koewire.PlanTokens) **int64 { return &t.Input }, func(u *Untold) *int64 { return &u.Input }},
	{"output", provider.CountOutput, func(t *provider.PrintTokens) int64 { return t.Output },
		func(t *koewire.PlanTokens) **int64 { return &t.Output }, func(u *Untold) *int64 { return &u.Output }},
	{"read from cache", provider.CountCacheRead, func(t *provider.PrintTokens) int64 { return t.CacheRead },
		func(t *koewire.PlanTokens) **int64 { return &t.CacheRead }, func(u *Untold) *int64 { return &u.CacheRead }},
	{"written to cache", provider.CountCacheWrite, func(t *provider.PrintTokens) int64 { return t.CacheWrite },
		func(t *koewire.PlanTokens) **int64 { return &t.CacheWrite }, func(u *Untold) *int64 { return &u.CacheWrite }},
}

// Untold is what some agents of a step did not tell of what they spent,
// so that what the step keeps of it is of the rest of them alone, and its
// words say so (spentWords, tokenWords): Turns, how many of the agents
// launched for it told no turn, one that still runs and one whose end was
// never read among them; and, of the agents that told some of their
// tokens (PlanTokens.agents), how many did not tell each count. The plan's
// file keeps it of each step, beside the step's usage and tokens, which
// KoeWire carries without it. None is every one of them told it, which is
// also how a step from before it was kept reads.
type Untold struct {
	Turns      int64 `json:"turns,omitempty"`
	Input      int64 `json:"input,omitempty"`
	Output     int64 `json:"output,omitempty"`
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
}

// plus is Untold's +.
func (u Untold) plus(v Untold) Untold {
	u.Turns += v.Turns
	for _, c := range tokenCounts {
		*c.untold(&u) += *c.untold(&v)
	}
	return u
}

// untoldOf are the counts the tokens of one agent lack.
func untoldOf(told *koewire.PlanTokens) Untold {
	var out Untold
	for _, c := range tokenCounts {
		if *c.in(told) == nil {
			*c.untold(&out) = 1
		}
	}
	return out
}

// toldTokens are the tokens of one agent as the plan keeps them: each
// count it told, and none of those it did not. nil when it told none.
func toldTokens(t *provider.PrintTokens) *koewire.PlanTokens {
	if t == nil || t.Unknown == provider.CountsAll {
		return nil
	}
	out := &koewire.PlanTokens{Agents: 1}
	for _, c := range tokenCounts {
		if t.Unknown&c.unknown == 0 {
			*c.in(out) = new(c.told(t))
		}
	}
	return out
}

// addTokens is PlanTokens' +: the agents that told add, and so does each
// count, which is that of the agents that told it. nil is none.
func addTokens(a, b *koewire.PlanTokens) *koewire.PlanTokens {
	if a == nil || b == nil {
		if a == nil {
			a = b
		}
		if a == nil {
			return nil
		}
		return new(*a)
	}
	out := &koewire.PlanTokens{Agents: a.Agents + b.Agents}
	for _, c := range tokenCounts {
		switch x, y := *c.in(a), *c.in(b); {
		case x != nil && y != nil:
			*c.in(out) = new(*x + *y)
		case x != nil:
			*c.in(out) = x
		default:
			*c.in(out) = y
		}
	}
	return out
}

// storedMetrics is what the plan keeps of the step's metrics: what the
// engine counted, without what is derived when sent. nil when nothing.
func storedMetrics(m *koewire.PlanStepMetrics) *koewire.PlanStepMetrics {
	if m == nil || (m.Agents == 0 && m.Agent == nil && m.Tokens == nil) {
		return nil
	}
	return &koewire.PlanStepMetrics{Agents: m.Agents, Agent: m.Agent, Tokens: m.Tokens}
}

// contractHolder is the nearest step that holds s and has a written
// contract: the one a review step s judges, also while that contract waits
// to be approved again. nil when none has.
func (t StepTree) contractHolder(s *koewire.PlanStep) *koewire.PlanStep {
	for at := t.byID[parentOf(s)]; at != nil; at = t.byID[parentOf(at)] {
		if written(at.Contract) {
			return at
		}
	}
	return nil
}

// MetricsOf gives what each step of the plan took as it is sent: what the
// plan keeps of it and what is derived from the tree. A review step has
// its round, and with a verdict what it found; a step whose contract a
// review judged has the corrections it needed, 0 when it needed none. nil
// for a step with nothing of it.
func MetricsOf(p *koewire.Plan) func(s *koewire.PlanStep) *koewire.PlanStepMetrics {
	t := TreeOf(p)
	// By the id of a step with a contract: whether a review judged it, and
	// the corrections the engine added after its reviews.
	judged, rounds := map[string]bool{}, map[string]int64{}
	for i := range p.Steps {
		k := &p.Steps[i]
		switch {
		case k.Kind == koewire.PlanStepKindReview && k.Verdict != nil:
			if of := t.contractHolder(k); of != nil {
				judged[of.ID] = true
			}
		case k.Kind == koewire.PlanStepKindWork && k.ReviewID != nil:
			if of := t.contractHolder(k); of != nil {
				rounds[of.ID]++
			}
		}
	}
	return func(s *koewire.PlanStep) *koewire.PlanStepMetrics {
		m := koewire.PlanStepMetrics{}
		if stored := storedMetrics(s.Metrics); stored != nil {
			m = *stored
		}
		derived := false
		if s.Kind == koewire.PlanStepKindReview {
			m.Round, derived = new(int64(t.correctionRound(s)+1)), true
			if s.Verdict != nil {
				m.Findings = findingCounts(s.Verdict)
			}
		}
		if judged[s.ID] {
			m.Rounds, derived = new(rounds[s.ID]), true
		}
		if !derived && storedMetrics(&m) == nil {
			return nil
		}
		return &m
	}
}

// findingCounts is how many findings of each kind the verdict has: the one
// count of them, for what a review step took and for the line of a review
// (Record.ReviewLine).
func findingCounts(v *koewire.PlanStepVerdict) *koewire.PlanFindingCounts {
	out := &koewire.PlanFindingCounts{}
	for _, f := range v.Findings {
		switch f.Kind {
		case koewire.PlanFindingKindBlocking:
			out.Blocking++
		case koewire.PlanFindingKindPreexisting:
			out.Preexisting++
		default:
			out.Notes++
		}
	}
	return out
}

// Spend is what the agents of the plan's steps spent so far, added up: the
// one sum of the plan, which the plan carries when sent (Plan.spend). It
// is read from the steps alone, so it is the same after a restart; a step
// removed from the plan had not started, and spent nothing. nil when no
// agent was launched.
func Spend(p *koewire.Plan) *koewire.PlanSpend { return spendOf(p, everyStep) }

// everyStep takes every step of a plan.
func everyStep(*koewire.PlanStep) bool { return true }

// spendOf is the sum of the plan (Spend) over the steps of takes alone.
func spendOf(p *koewire.Plan, of func(*koewire.PlanStep) bool) *koewire.PlanSpend {
	out := &koewire.PlanSpend{}
	for i := range p.Steps {
		s := &p.Steps[i]
		if !of(s) {
			continue
		}
		if s.Metrics != nil {
			out.Agents += s.Metrics.Agents
			out.Tokens = addTokens(out.Tokens, s.Metrics.Tokens)
		}
		if s.Usage != nil {
			u := *s.Usage
			if out.Usage != nil {
				u = AddUsage(*out.Usage, u)
			}
			out.Usage = &u
		}
	}
	if out.Agents == 0 && out.Usage == nil {
		return nil
	}
	return out
}

// TemplateSpend is what the steps with one `template` label spent.
type TemplateSpend struct {
	// Template is the label; "" is the steps that have none.
	Template string
	// Spend is their sum, as Spend is the plan's: nil when no agent was
	// launched for them, as with a reviewed step that holds the steps of
	// other labels and has none of its own.
	Spend *koewire.PlanSpend
	// Reviewed is how many of them a review judged, and Rounds the
	// corrections those needed (PlanStepMetrics.rounds).
	Reviewed, Rounds int64
	// Line says it all, as SpendLine says the plan's.
	Line string
}

// SpendByTemplate is the plan's sum (Spend) split by the `template` label
// of its steps: what each template
// cost, for whoever looks after the templates. One entry per label, in the
// order the plan's steps first have it, and a last one for the steps with
// no label. A step counts by its own label and by nothing else: what an
// agent adds has the label that agent gave it, and a correction and its
// review have the one of the review they come from (addCorrection); and
// the corrections a reviewed step needed count by the label of that step,
// which is where they are kept (MetricsOf), whatever the steps it holds
// have. A group is given when an agent was launched for it or a review
// judged one of its steps, and each step is in one group, so the groups
// add up to the plan's sum in everything it has, its rounds of corrections
// too, however the labels are spread. nil when no step has a label: there
// is nothing to split by.
func (r *Record) SpendByTemplate() []TemplateSpend {
	p := &r.Plan
	var labels []string
	for i := range p.Steps {
		if label := deref(p.Steps[i].Template); label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	if len(labels) == 0 {
		return nil
	}
	var out []TemplateSpend
	for _, label := range append(labels, "") {
		of := func(s *koewire.PlanStep) bool { return deref(s.Template) == label }
		g := TemplateSpend{Template: label, Spend: spendOf(p, of)}
		if g.Line, g.Reviewed, g.Rounds = r.spendLine(g.Spend, of); g.Line != "" {
			out = append(out, g)
		}
	}
	return out
}

// The words of what a step, and a plan, took. One wording, for get_plan,
// plan_status and the plan's document.

// countWords is n with its noun: «1 agent», «3 agents».
func countWords(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return thousands(n) + " " + many
}

// thousands is n with its thousands apart: 1,234,567.
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for at := len(s) - 3; at > 0 && s[at-1] != '-'; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}

// agentTime is the time agents ran, to the second: «45s», «4m 10s», «1h 2m
// 5s».
func agentTime(ms int64) string {
	d := (time.Duration(ms) * time.Millisecond).Round(time.Second)
	h, m, s := int64(d/time.Hour), int64(d%time.Hour/time.Minute), int64(d%time.Minute/time.Second)
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

// tokenWords are the tokens of agents, as each split them, untold being
// the counts some of those that told any left untold. What none told is
// said so, never given as none spent; and a count that is of some of them
// alone says of how many, so a sum of part of the agents is not read as
// that of all. ended says an agent ended: before that there is nothing to
// tell yet.
func tokenWords(tk *koewire.PlanTokens, untold Untold, agents int64, ended bool) string {
	if tk == nil {
		if !ended {
			return ""
		}
		return "tokens: not told by " + map[bool]string{true: "its agent", false: "its agents"}[agents <= 1]
	}
	// Of the agents launched, those that told any; of those, the ones that
	// told each count.
	of, some := "", " (told by %d of "+countWords(tk.Agents, "agent", "agents")+")"
	if tk.Agents < agents {
		of, some = fmt.Sprintf(" (told by %d of %s)", tk.Agents, countWords(agents, "agent", "agents")), " (by %d of those "+itoa(tk.Agents)+")"
	}
	var parts []string
	for _, c := range tokenCounts {
		n := *c.in(tk)
		if n == nil {
			parts = append(parts, c.what+" not told")
			continue
		}
		part := thousands(*n) + " " + c.what
		if by := tk.Agents - *c.untold(&untold); by < tk.Agents {
			part += fmt.Sprintf(some, by)
		}
		parts = append(parts, part)
	}
	return "tokens" + of + ": " + strings.Join(parts, ", ")
}

// spentWords is what agents spent, in one line: how many were launched,
// which agent and models, their time and turns, their tokens as they split
// them and the cost they reported, each only when there is something of
// it. Their usage keeps what no agent told as 0 (AgentUsage), which is not
// said as none: agents that ran made turns, so no turn is «turns not
// told», and turns some of them did not tell say of how many, as a count
// of tokens does (untold). "" when no agent was launched.
func spentWords(agents int64, agent string, u *koewire.AgentUsage, tk *koewire.PlanTokens, untold Untold) string {
	if agents == 0 && u == nil {
		return ""
	}
	who := countWords(agents, "agent", "agents")
	var names []string
	if agent != "" {
		names = append(names, agent)
	}
	if u != nil && len(u.Models) > 0 {
		names = append(names, map[bool]string{true: "model ", false: "models "}[len(u.Models) == 1]+strings.Join(u.Models, ", "))
	}
	if len(names) > 0 {
		who += " (" + strings.Join(names, "; ") + ")"
	}
	parts := []string{who}
	if u != nil {
		turns := "turns not told"
		if u.Turns > 0 {
			turns = countWords(u.Turns, "turn", "turns")
			if untold.Turns > 0 {
				turns += fmt.Sprintf(" (told by %d of %s)", agents-untold.Turns, countWords(agents, "agent", "agents"))
			}
		}
		parts = append(parts, agentTime(u.WallClockMs)+" of agent time", turns)
	}
	line := strings.Join(parts, ", ")
	if tokens := tokenWords(tk, untold, agents, u != nil); tokens != "" {
		line += "; " + tokens
	}
	if u != nil && u.CostMicroUsd != nil {
		line += fmt.Sprintf("; cost its agents reported: %.2f USD", float64(*u.CostMicroUsd)/1e6)
	}
	return line
}

// TookLine is what the step s of the plan took, in one line, m being its
// metrics as they are sent (MetricsOf): the round of a review an agent was launched
// for, the corrections a reviewed step needed, and what its agents spent.
// What a review found is not here: Record.ReviewLine says it. "" when
// there is nothing of it.
func (r *Record) TookLine(s *koewire.PlanStep, m *koewire.PlanStepMetrics) string {
	if m == nil {
		return ""
	}
	var parts []string
	if m.Round != nil && m.Agents > 0 {
		parts = append(parts, "round "+itoa(*m.Round))
	}
	if m.Rounds != nil {
		if *m.Rounds == 0 {
			parts = append(parts, "no correction needed")
		} else {
			parts = append(parts, countWords(*m.Rounds, "round of corrections", "rounds of corrections"))
		}
	}
	if spent := spentWords(m.Agents, deref(m.Agent), s.Usage, m.Tokens, r.stepPrivate(s.ID).Untold); spent != "" {
		parts = append(parts, spent)
	}
	return strings.Join(parts, "; ")
}

// SpendLine is what the agents of the plan spent so far, in one line, and
// the rounds of corrections its reviewed steps needed. "" when no agent
// was launched.
func (r *Record) SpendLine() string {
	sp := Spend(&r.Plan)
	if sp == nil {
		return ""
	}
	line, _, _ := r.spendLine(sp, everyStep)
	return line
}

// spendLine says sp, the sum of the steps of takes (spendOf), in one line,
// with the rounds of corrections the reviewed steps among them needed,
// which it also counts: how many a review judged, and their rounds. A nil
// sp, no agent launched for them, leaves the line with its reviewed steps
// alone, and "" when it has none.
func (r *Record) spendLine(sp *koewire.PlanSpend, of func(*koewire.PlanStep) bool) (line string, reviewed, rounds int64) {
	p := &r.Plan
	metrics := MetricsOf(p)
	var untold Untold
	for i := range p.Steps {
		s := &p.Steps[i]
		if !of(s) {
			continue
		}
		untold = untold.plus(r.stepPrivate(s.ID).Untold)
		if m := metrics(s); m != nil && m.Rounds != nil {
			reviewed, rounds = reviewed+1, rounds+*m.Rounds
		}
	}
	var parts []string
	if sp != nil {
		parts = append(parts, spentWords(sp.Agents, "", sp.Usage, sp.Tokens, untold))
	}
	if reviewed > 0 {
		parts = append(parts, fmt.Sprintf("%s in %s", countWords(rounds, "round of corrections", "rounds of corrections"),
			countWords(reviewed, "reviewed step", "reviewed steps")))
	}
	return strings.Join(parts, "; "), reviewed, rounds
}
