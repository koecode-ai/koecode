// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// snakeWord is how Koe's prompt writes a tool: a bare snake_case name.
var snakeWord = regexp.MustCompile(`\b[a-z][a-z0-9]*(?:_[a-z0-9]+)+\b`)

// promptWord is a word of Koe's prompt that is of a tool Koe may call: an
// argument of it, which is a property of its schema, or, with field, a
// field of its answer, which its description names.
type promptWord struct {
	tool  string
	field bool
}

// promptWords are the words of Koe's prompt that are not KoeCode tools but
// an argument or an answer's field of one: the snake_case ones wherever the
// prompt writes them, and the plain ones it writes between backticks where
// it tells how a plan made of steps is led and integrated. A word its tool
// no longer has fails TestKoePromptNamesOnlyItsTools, and so does a new word
// that is neither a tool nor here.
var promptWords = map[string]promptWord{
	"is_main":           {"list_sessions", true},
	"plan_series":       {"post_decision", false},
	"accept_unreviewed": {"integrate_plan", false},
	"another_round":     {"answer_step", false},
	"max_added_steps":   {"update_plan", false},
	"spent_by_template": {"get_plan", true},
	"koe_may_integrate": {"get_plan", true},
	"project":           {"plan_templates", false},
	"name":              {"plan_templates", false},
	"steps":             {"create_plan", false},
	"step":              {"get_plan", false},
	"answer":            {"answer_step", false},
	"spent":             {"get_plan", true},
	"unreviewed":        {"get_plan", true},
	"allowed":           {"get_plan", true},
	"why":               {"get_plan", true},
}

// promptAnswerFields are the snake_case words of Koe's prompt that are a
// field of a tool's answer the catalogue does not describe.
var promptAnswerFields = []string{
	"main_session", // list_projects' field
}

// promptQuoted are the words Koe's prompt writes between backticks.
var promptQuoted = regexp.MustCompile("`([a-z_]+)`")

// schemaProperties adds to names the properties the JSON schema declares,
// those of its properties and of the items of its lists too.
func schemaProperties(schema map[string]any, names map[string]bool) {
	if props, ok := schema["properties"].(map[string]any); ok {
		for name, sub := range props {
			names[name] = true
			if sub, ok := sub.(map[string]any); ok {
				schemaProperties(sub, names)
			}
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		schemaProperties(items, names)
	}
}

// toolNames reports whether the tool Koe may call has word as w says it is.
// An argument is a property of its schema: that its description happens to
// contain the word, as any description contains «answer», «step» or «name»,
// says nothing. A field of its answer has no schema, so its description
// names it: between backticks or, a snake_case word, which reads as nothing
// else, bare.
func toolNames(word string, w promptWord) bool {
	t, ok := catalog.LookupForRole(catalog.RoleOrchestrator, w.tool)
	if !ok {
		return false
	}
	if w.field {
		return strings.Contains(t.Description, "`"+word+"`") ||
			(strings.Contains(word, "_") && regexp.MustCompile(`(^|[^a-z0-9_])`+word+`($|[^a-z0-9_])`).MatchString(t.Description))
	}
	var schema map[string]any
	if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
		return false
	}
	names := map[string]bool{}
	schemaProperties(schema, names)
	return names[word]
}

// badPromptTools are the snake_case words of prompt that are not a KoeCode
// tool Koe (orchestrator) lists, nor a word of promptWords that its tool
// has, nor in promptAnswerFields, each once. A retired tool, which Koe may
// still call but no longer lists, is one.
func badPromptTools(prompt string) []string {
	var bad []string
	for _, w := range snakeWord.FindAllString(prompt, -1) {
		if slices.Contains(promptAnswerFields, w) || slices.Contains(bad, w) {
			continue
		}
		if of, ok := promptWords[w]; ok && toolNames(w, of) {
			continue
		}
		if !catalog.RoleOrchestrator.Lists(w) {
			bad = append(bad, w)
		}
	}
	return bad
}

// Every KoeCode tool Koe's prompt names, rendered for each kind of agent, is
// in the catalogue and Koe sees it: Koe never tries a tool it lacks.
func TestKoePromptNamesOnlyItsTools(t *testing.T) {
	for _, agent := range []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderCodex, koewire.AgentProviderOpencode, koewire.AgentProviderAcp} {
		for _, injected := range []bool{false, true} {
			prompt := session.KoePrompt(session.KoePromptFor{Agent: agent, Memory: "/k/CLAUDE.md", MemoryInjected: injected})
			if bad := badPromptTools(prompt); len(bad) > 0 {
				t.Errorf("%s: Koe's prompt names tools Koe does not have: %s", agent, strings.Join(bad, ", "))
			}
			if !strings.Contains(prompt, "app_guide (the guide's index, then the page)") {
				t.Errorf("%s: Koe's prompt no longer looks the guide up with app_guide, index then page", agent)
			}
		}
	}
	// The check catches a name the engine does not serve, or a tool Koe
	// does not see, and names it.
	planted := "Look it up with whats_new, then project_context, then finish_step, then unknown_tool, then app_guide."
	if got, want := badPromptTools(planted), []string{"whats_new", "project_context", "finish_step", "unknown_tool"}; !slices.Equal(got, want) {
		t.Errorf("badPromptTools(%q) = %v, want %v", planted, got, want)
	}
	// Every word of the list is still of its tool: an argument or a field
	// renamed in the catalogue fails here, not in a conversation of Koe's.
	for word, of := range promptWords {
		if !toolNames(word, of) {
			t.Errorf("%s no longer has %s, which Koe's prompt gives as its", of.tool, word)
		}
	}
	// A word is not taken for an argument because a description says it:
	// answer_step's and get_plan's descriptions say «step», «answer» and
	// «plan», and skip_step takes no `answer`. Nor is a plain word taken
	// for a field because a description uses it in a sentence.
	for word, of := range map[string]promptWord{
		"accept_unreviewed": {"answer_step", false},
		"answer":            {"skip_step", false},
		"outcome":           {"finish_step", false}, // a tool Koe does not have
		"spent":             {"plan_status", true},  // «what its agents spent so far»
		"unreviewed":        {"get_plan", false},    // a field, not an argument
	} {
		if toolNames(word, of) {
			t.Errorf("toolNames takes %q as of %s, which does not have it so", word, of.tool)
		}
	}
}

// What Koe's prompt says of the plans, which are made of steps, names their
// tools, their arguments and the built-in way in (a template) as the
// catalogue has them, says what is Koe's and what is the user's, and says
// nothing of the plans of components and tasks.
func TestKoePromptLeadsAPlanMadeOfSteps(t *testing.T) {
	prompt := session.KoePrompt(session.KoePromptFor{Agent: koewire.AgentProviderClaudeCode, Memory: "/k/CLAUDE.md"})
	for _, old := range []string{"component", "closing step", "builder", "verifier", "drafter", "draft_phase", "plan task", "blocked task", "every task", "in testing"} {
		if strings.Contains(prompt, old) {
			t.Errorf("Koe's prompt still speaks of the plans of components and tasks: %q", old)
		}
	}
	if !strings.Contains(prompt, "tree of steps") {
		t.Error("Koe's prompt does not say what a plan is made of")
	}
	const opens = "- Running a plan, the way the user wants it"
	start := strings.Index(prompt, opens)
	if start < 0 {
		t.Fatalf("Koe's prompt lacks %q", opens)
	}
	part := prompt[start:]
	part, _, _ = strings.Cut(part, "\n- ")
	for _, want := range []string{
		"plan_templates", "`project`", "`name`", "skeleton",
		"never remove a block's contract or its review",
		"create_plan", "`steps`", "add_steps", "update_step", "remove_step",
		"Launch it (start_plan) with the user's OK, since it runs unattended for a long time",
		"the plan stops at a contract step once its agent wrote the contract, and nothing of its block is built before it is approved",
		// The contract is read in the block, whose number the stop gives,
		// and approved at the contract step, which is the one stopped.
		"In a plan you own it is yours to review: read it in the block (get_plan with `step`, the block's number, which the stop gives)",
		"approve it at the contract step with answer_step without `answer`, which freezes it, or send it back with `answer` saying what to change",
		"Bring to the user only what is theirs in it (product behaviour, scope, priorities), one question at a time, with your recommendation",
		"A stopped step reaches the plan's owner and says why it stopped and what each answer does",
		// A text is for a fresh agent of the step: a step that holds
		// others, a contract its owner changed and what a skipped step left
		// have none, and the engine refuses it there.
		"with `answer` a fresh agent does it again with your text (a stop no agent would answer takes none, and says so)",
		"skip_step gives it up with the steps it holds",
		"Decide yourself when the decision is not the user's, otherwise escalate it, tied to the plan",
		"A step you skip, a review you answer with a text, whatever stopped it, or take as it is with its blocking findings, and a contract you change once a review judged it, leave the plan's integration to the user",
		"up to the plan's `max_added_steps`",
		"You change it only while it is stopped, and only steps that have not started",
		"they stay when that agent plans again, which removes the rest of what it added",
		"get_plan", "`spent`", "`spent_by_template`", "`unreviewed`", "`koe_may_integrate`",
		"Nothing limits what a plan spends: tell the user the cost, never stop a plan for it",
		"pass `accept_unreviewed` only once the user, told which steps, agreed",
	} {
		if !strings.Contains(part, want) {
			t.Errorf("Koe's prompt lacks, of the plans made of steps: %q", want)
		}
	}
	// Each word it names between backticks, there and where it says what
	// Koe integrates on its own, is an argument or an answer's field of a
	// tool of Koe's.
	const own = "- On your own, in a turn the user did not open,"
	at := strings.Index(prompt, own)
	if at < 0 {
		t.Fatalf("Koe's prompt lacks %q", own)
	}
	integrates := prompt[at:]
	integrates, _, _ = strings.Cut(integrates, "\n")
	for _, m := range promptQuoted.FindAllStringSubmatch(part+integrates, -1) {
		word := m[1]
		if of, ok := promptWords[word]; !ok || !toolNames(word, of) {
			t.Errorf("Koe's prompt names `%s`, which is of no tool the test knows, or its tool no longer has it", word)
		}
	}
	// What Koe integrates on its own: the conditions the engine checks,
	// with the reading of get_plan that says whether they are met.
	for _, want := range []string{
		"you integrate one (integrate_plan) on your own only when it is completed, none of its steps was skipped, none of its reviews was taken with its blocking findings, answered with a text by its owner or judged before its contract was changed, and a review covers every change, what parallel steps changed together too: get_plan says it in `koe_may_integrate` (`allowed`, and `why` when it is not), which is what the engine checks",
		"Any other plan is the user's to integrate, and you never accept changes without a review on your own (`accept_unreviewed`)",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("Koe's prompt lacks %q", want)
		}
	}
}

// Who decides to give up a step of a plan is said once: whoever
// owns the plan, when the decision is not the user's. Koe's prompt and the
// descriptions of the tools that skip say that one thing, as the one that
// answers a stopped step does; a description that sent every skip to the
// user would contradict the prompt Koe reads beside it.
func TestWhoSkipsIsSaidOnce(t *testing.T) {
	const rule = "when the decision is not the user's"
	for _, name := range []string{"skip_step", "answer_step"} {
		tool, ok := catalog.LookupForRole(catalog.RoleOrchestrator, name)
		if !ok {
			t.Fatalf("Koe lacks %s", name)
		}
		if !strings.Contains(tool.Description, rule) {
			t.Errorf("%s does not say who decides (%q): %s", name, rule, tool.Description)
		}
		if strings.Contains(tool.Description, "Ask the user first") {
			t.Errorf("%s sends every call to the user, against Koe's prompt: %s", name, tool.Description)
		}
	}
	prompt := session.KoePrompt(session.KoePromptFor{Agent: koewire.AgentProviderClaudeCode, Memory: "/k/CLAUDE.md"})
	for _, want := range []string{
		"answer_step or skip_step " + rule,
		"Decide yourself " + rule + ", otherwise escalate it",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("Koe's prompt lacks %q", want)
		}
	}
}

// What is new in KoeCode is each app's: Koe's prompt sends the user there
// and never promises release notes it does not have.
func TestKoePromptSendsWhatsNewToTheApp(t *testing.T) {
	prompt := session.KoePrompt(session.KoePromptFor{Agent: koewire.AgentProviderClaudeCode, Memory: "/k/CLAUDE.md"})
	if strings.Contains(prompt, "whats_new") {
		t.Error("Koe's prompt still names whats_new")
	}
	for _, want := range []string{
		"their app's what's new",
		"never make them up",
		"a short spoken summary, never the whole text",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("Koe's prompt lacks %q", want)
		}
	}
}
