// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package catalog

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// The first tools: devices, tasks, sessions, the engine's messages between
// sessions, processes, knowledge and the editor, in the catalogue's order.
var coreTools = []string{
	"copy_to_clipboard",
	"open_webview", "webview_navigate", "webview_console_logs", "webview_screenshot",
	"list_tasks", "create_task", "update_task", "delete_task",
	"list_sessions", "open_session", "create_session", "delete_session", "stop_session", "clear_session",
	"send_message", "list_recipients",
	"list_processes", "define_process", "remove_process", "start_process", "stop_process", "restart_process", "get_process_output",
	"knowledge",
	"open_file", "get_editor_state",
}

// The plan tools, in the catalogue's order.
var planTools = []string{
	"list_plans", "get_plan", "plan_status", "create_plan", "update_plan",
	"archive_plan",
	"delete_plan",
}

// The tools of the plans made of steps, which the app never had: the
// user's sessions and Koe see them, as they see the plan tools.
var stepTools = []string{"add_steps", "update_step", "remove_step", "plan_templates", "answer_step", "skip_step"}

// The tool of the agent of a step, which the app never had either.
var stepAgentTools = []string{"finish_step"}

// The plan lifecycle tools, which drive the plan run.
var planLifecycle = []string{"start_plan", "integrate_plan", "pause_plan", "resume_plan", "abort_plan", "set_plan_owner"}

// Koe's organisation tools, in the catalogue's order: only the orchestrator
// sees them.
var koeOrganization = []string{
	"get_sessions_overview", "get_session_history",
	"update_session", "list_projects", "create_project", "update_project", "delete_project",
}

// A session's tools about its own project: only standard sessions see them.
var sessionProject = []string{"project_context"}

// The decision inbox's tools, answer_question, Koe's mode and the pause, in
// the catalogue's order: only the orchestrator sees them.
var koeDecisions = []string{"post_decision", "post_user_action", "list_decisions", "withdraw_decision", "record_user_answer", "answer_question", "pass_question", "supervise_session", "release_session", "pause_koe"}

// The catalogue: all of the above, in order.
var catalogue = []string{
	"copy_to_clipboard",
	"open_webview", "webview_navigate", "webview_console_logs", "webview_screenshot",
	"list_tasks", "create_task", "update_task", "delete_task",
	"list_sessions", "list_agents", "open_session", "create_session", "delete_session", "stop_session", "clear_session",
	"send_message", "list_recipients", "withdraw_message",
	"get_sessions_overview", "get_session_history",
	"update_session", "list_projects", "create_project", "update_project", "delete_project",
	"project_context",
	"list_plans", "get_plan", "plan_status", "create_plan", "update_plan",
	"add_steps", "update_step", "remove_step", "plan_templates", "archive_plan",
	"start_plan", "integrate_plan", "pause_plan", "resume_plan", "abort_plan", "set_plan_owner",
	"answer_step", "skip_step",
	"finish_step",
	"delete_plan",
	"list_processes", "define_process", "remove_process", "start_process", "stop_process", "restart_process", "get_process_output",
	"list_mcp_servers", "define_mcp_server", "remove_mcp_server", "set_mcp_server_enabled",
	"list_global_mcp_servers", "define_global_mcp_server", "remove_global_mcp_server",
	"knowledge",
	"open_file", "get_editor_state",
	"end_voice_mode",
	"post_decision", "post_user_action", "list_decisions", "withdraw_decision", "record_user_answer", "answer_question", "pass_question", "supervise_session", "release_session", "pause_koe",
	"inform_user",
	"app_guide",
	"ask_user",
}

// The in-app guide, which the engine serves from the single source of the
// guide.
var guideTools = []string{"app_guide"}

// Koe's tools on each project's MCP servers and the global ones, which the
// app never had.
var koeMCP = []string{
	"list_mcp_servers", "define_mcp_server", "remove_mcp_server", "set_mcp_server_enabled",
	"list_global_mcp_servers", "define_global_mcp_server", "remove_global_mcp_server",
}

// The engine's own tools, which the app never had.
var engineOnly = slices.Concat([]string{"inform_user", "ask_user"}, koeMCP)

// The voice tool, which the app got after the record of its tools was
// taken: the user's sessions and Koe see it, never a plan agent.
var voiceTools = []string{"end_voice_mode"}

// The engine's agent catalogue, which the app never had as a tool: the
// user's sessions and Koe see it, to create a session with an agent of
// their choice, never a plan agent.
var agentCatalogTools = []string{"list_agents"}

// The engine's message tool the app never had: a sender takes back one of
// its messages still waiting. Whoever sends messages sees it (the user's
// sessions and Koe), never a plan agent.
var messageTools = []string{"withdraw_message"}

// koeOwn are the engine's own tools only Koe sees: its informative message
// to the user and each project's MCP servers.
var koeOwn = slices.Concat([]string{"inform_user"}, koeMCP)

// These arguments must remain optional.
var engineArguments = map[string][]string{
	"app_guide": {"language"},
	// The place to open it, when the user asks for one (internal/devices
	// chooses the client otherwise).
	"open_webview": {"target"},
	"open_file":    {"target"},
	// The agent and the model of the new session, which the app chose in
	// «New session».
	"create_session": {"agent", "model"},
	// A plan made of steps: its tree at creation, the limit of the steps
	// its agents add, and one step in full.
	"create_plan": {"steps", "max_added_steps"},
	"update_plan": {"max_added_steps"},
	"get_plan":    {"step"},
	// The acceptance of what no review covers in a plan made of steps.
	"integrate_plan": {"accept_unreviewed"},
	// The list is paged and gives one whole task by its id.
	"list_tasks": {"cursor", "task_id"},
	// An escalation's topic, the title of its alert.
	"post_decision":    {"topic"},
	"post_user_action": {"topic"},
}

func TestCatalogue(t *testing.T) {
	if got := Names(); !slices.Equal(got, catalogue) {
		t.Fatalf("catalogue:\n%v\nwant:\n%v", got, catalogue)
	}
	all := slices.Concat(coreTools, voiceTools, agentCatalogTools, messageTools, planTools, stepTools, stepAgentTools, planLifecycle, koeOrganization, sessionProject, koeDecisions, guideTools, engineOnly)
	if len(Tools()) != len(all) {
		t.Fatalf("%d tools, want %d", len(Tools()), len(all))
	}
	for _, name := range all {
		if _, ok := Lookup(name); !ok {
			t.Errorf("%s is not in the catalogue", name)
		}
	}
	for name, args := range engineArguments {
		tool, ok := Lookup(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		checkOptionalArguments(t, tool.InputSchema, args)
	}
}

func TestToolsForRole(t *testing.T) {
	roles := []Role{RoleStandard, RoleOrchestrator}
	for _, role := range roles {
		for _, tool := range ForRole(role) {
			if _, ok := LookupForRole(role, tool.Name); !ok {
				t.Errorf("%s: LookupForRole(%s) refuses a tool it lists", role, tool.Name)
			}
		}
		if !role.Known() {
			t.Errorf("%s is not known", role)
		}
	}
	// The rules on each role, by name.
	std := names(ForRole(RoleStandard))
	hidden := slices.Concat([]string{"delete_plan"}, stepAgentTools, koeOrganization, koeDecisions, engineOnly)
	want := slices.DeleteFunc(slices.Clone(catalogue), func(name string) bool { return slices.Contains(hidden, name) })
	if !slices.Equal(std, want) {
		t.Errorf("standard: %v, want %v", std, want)
	}
	// No session alerts the user itself: the engine decides every alert.
	// show_notification is gone from every role; Koe tells the user with
	// inform_user.
	for _, role := range []Role{RoleStandard, RoleOrchestrator} {
		if _, ok := LookupForRole(role, "show_notification"); ok {
			t.Errorf("%s may call show_notification", role)
		}
	}
	if _, ok := LookupForRole(RoleStandard, "inform_user"); ok {
		t.Error("standard may call inform_user")
	}
	for _, name := range slices.Concat(koeOrganization, koeDecisions, koeOwn) {
		if slices.Contains(std, name) {
			t.Errorf("standard sees %s", name)
		}
		if _, ok := LookupForRole(RoleStandard, name); ok {
			t.Errorf("standard may call %s", name)
		}
		if _, ok := LookupForRole(RoleOrchestrator, name); !ok {
			t.Errorf("the orchestrator may not call %s", name)
		}
	}
	notAgents := func(n string) bool {
		return slices.Contains(stepAgentTools, n) || slices.Contains(sessionProject, n) ||
			(slices.Contains(engineOnly, n) && !slices.Contains(koeOwn, n))
	}
	if orch := names(ForRole(RoleOrchestrator)); !slices.Equal(orch, slices.DeleteFunc(slices.Clone(catalogue), notAgents)) {
		t.Errorf("orchestrator: %v", orch)
	}
	for role, want := range map[Role][]string{
		// The agent of a step, a role the app never had; and the reviewer
		// of a review step, which is not given the plan: it carries what
		// the agents whose work it judges said of it.
		RoleWorker:   {"get_plan", "add_steps", "plan_templates", "finish_step"},
		RoleReviewer: {"finish_step"},
		// What the agent of a contract step lists: a worker's tools without
		// the steps it does not add.
		RoleContractWriter: {"get_plan", "plan_templates", "finish_step"},
	} {
		if !role.Known() {
			t.Errorf("%s is not known", role)
		}
		if got := names(ForRole(role)); !slices.Equal(got, want) {
			t.Errorf("%s: %v", role, got)
		}
	}
	for _, role := range []Role{RoleStandard, RoleOrchestrator} {
		for _, n := range stepAgentTools {
			if _, ok := LookupForRole(role, n); ok {
				t.Errorf("%s may call %s", role, n)
			}
		}
	}
	if _, ok := LookupForRole(RoleStandard, "delete_plan"); ok {
		t.Error("standard may call delete_plan")
	}
	// The guide is for the user's sessions and Koe, not for the plan agents.
	for _, role := range roles {
		_, ok := LookupForRole(role, "app_guide")
		if want := role == RoleStandard || role == RoleOrchestrator; ok != want || slices.Contains(names(ForRole(role)), "app_guide") != want {
			t.Errorf("%s and app_guide: %v, want %v", role, ok, want)
		}
	}
	if _, ok := LookupForRole(RoleWorker, "create_task"); ok {
		t.Error("a worker may call create_task")
	}
	// No role: standard. A role it does not know: nothing.
	if got := names(ForRole("")); !slices.Equal(got, std) {
		t.Errorf("no role: %v", got)
	}
	if ParseRole("") != RoleStandard || ParseRole("worker") != RoleWorker {
		t.Error("ParseRole")
	}
	for _, role := range []Role{"admin", "Orchestrator", "koe"} {
		if got := ForRole(role); len(got) != 0 || role.Known() {
			t.Errorf("%s: %v", role, names(got))
		}
		if _, ok := LookupForRole(role, "get_plan"); ok {
			t.Errorf("%s may call get_plan", role)
		}
	}
}

func checkOptionalArguments(t *testing.T, raw json.RawMessage, args []string) {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	props, _ := schema["properties"].(map[string]any)
	required, _ := schema["required"].([]any)
	for _, arg := range args {
		p, ok := props[arg].(map[string]any)
		if !ok || !slices.Contains([]any{"string", "object", "array", "integer", "boolean"}, p["type"]) || slices.Contains(required, any(arg)) {
			t.Errorf("the engine's argument %s: %v (required %v)", arg, props[arg], required)
		}
	}
}

func names(tools []Tool) []string {
	var out []string
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

// claudeCodeTextLimit is where Claude Code cuts the server's instructions and
// the description of a tool it loads up front, in characters: the model sees
// only the text before the cut (code.claude.com/docs/en/mcp, «Tool search for
// MCP server authors»).
const claudeCodeTextLimit = 4096

// The texts' budgets, in characters (runes), well under claudeCodeTextLimit:
// a text that outgrows its budget is rewritten shorter, not given a larger
// one. Every agent pays for them: OpenCode loads every tool up front, Codex
// and Claude Code each tool they look up, and Claude Code the instructions
// and the always_load tools in every turn.
const (
	maxInstructions     = 3000
	maxToolDescription  = 1000
	maxParamDescription = 800
)

// The instructions fit Claude Code's limit with room to spare, keep the rules
// that change what an agent does first, and mention the catalogue's tools
// and nothing else.
func TestInstructions(t *testing.T) {
	if n := utf8.RuneCountInString(Instructions); n > maxInstructions || n > claudeCodeTextLimit {
		t.Errorf("the instructions are %d characters, over the budget of %d (Claude Code cuts at %d)", n, maxInstructions, claudeCodeTextLimit)
	}
	if !strings.HasPrefix(Instructions, "Use these tools to work with KoeCode on the user's devices") {
		t.Errorf("instructions: %q", Instructions)
	}
	for _, rule := range []string{
		"Task ids are UUIDs: call `list_tasks` first.",
		"pending → in_progress (when you start) → done (when you finish, with a `resolution`",
		"Keep `notes` for the original requirement.",
		"take a session's name or UUID",
		"Write to another session only with `send_message`",
		"call `list_processes`; define and start it here instead of running it in background Bash",
		"Search it before asking how something is done; save only when the user agrees.",
		"their steps are not the task list",
		"`copy_to_clipboard` is the way to hand them text",
		"For servers on this machine pass a localhost URL, never its LAN IP or .local name",
		"keep the server on localhost (no `--host`)",
		"KoeCode alerts the user from what your session does (a permission, a question, a block, the end of a turn)",
		// The end of a turn does alert the user, as the sentence before
		// says: silence adds nothing to that.
		"Ending your turn in silence alerts no one beyond that, so end it with a summary.",
	} {
		if !strings.Contains(Instructions, rule) {
			t.Errorf("the instructions lack %q", rule)
		}
	}
	if strings.Contains(Instructions, "`whats_new`") {
		t.Error("the instructions mention whats_new")
	}
	// Every session reads the instructions: no tool only Koe has.
	if strings.Contains(Instructions, "`show_notification`") || strings.Contains(Instructions, "order of the user") {
		t.Error("the instructions mention show_notification or the user's orders")
	}
	for _, name := range append(slices.Clone(coreTools), "list_plans", "get_plan", "create_plan", "plan_templates", "app_guide") {
		if !strings.Contains(Instructions, "`"+name+"`") {
			t.Errorf("the instructions do not mention %s", name)
		}
	}
}

// instructionsArguments are the words the instructions write between
// backticks that are not a tool: an argument, with the tool it is of, or a
// flag of a program that is not KoeCode's (no tool).
var instructionsArguments = map[string]string{
	"resolution": "update_task",
	"notes":      "update_task",
	"to":         "send_message",
	"target":     "open_webview",
	"url":        "open_webview",
	"--host":     "",
}

// instructionsQuoted is how the instructions write a name: between backticks.
var instructionsQuoted = regexp.MustCompile("`([^`]+)`")

// badInstructionNames are the names text writes between backticks that are
// neither a tool every session may call, Koe too, nor an argument of
// instructionsArguments that its tool still has, each once.
func badInstructionNames(text string) []string {
	var bad []string
	for _, m := range instructionsQuoted.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if slices.Contains(bad, name) {
			continue
		}
		if tool, ok := instructionsArguments[name]; ok {
			if tool == "" {
				continue
			}
			if t, ok := Lookup(tool); ok {
				if _, has := t.schema.Properties[name]; has {
					continue
				}
			}
			bad = append(bad, name)
			continue
		}
		if !RoleStandard.Lists(name) || !RoleOrchestrator.Lists(name) {
			bad = append(bad, name)
		}
	}
	return bad
}

// Every session reads the instructions, Koe too: each name they write
// between backticks is a tool both list, or an argument its tool has. So
// they name no tool the engine does not serve, none of Koe's alone, of a
// plan agent's or retired, and no argument that was renamed. They say that
// a plan is made of steps and where one starts.
func TestInstructionsNameOnlyWhatEverySessionHas(t *testing.T) {
	if bad := badInstructionNames(Instructions); len(bad) > 0 {
		t.Errorf("the instructions name what a session does not have: %s", strings.Join(bad, ", "))
	}
	planted := "Use `whats_new`, `inform_user`, `finish_step`, `project_context`, `unknown_tool`, `list_tasks` and `nope`; pass `to`."
	if got, want := badInstructionNames(planted), []string{"whats_new", "inform_user", "finish_step", "project_context", "unknown_tool", "nope"}; !slices.Equal(got, want) {
		t.Errorf("badInstructionNames(%q) = %v, want %v", planted, got, want)
	}
	for _, rule := range []string{
		"A plan is a tree of steps, each done by a fresh agent.",
		"Start it from `plan_templates`; `create_plan` says how.",
		"its events (a step stopped, an agent held, its end) reach you as a [KoeCode] message",
		"Answer them (`answer_step`, `skip_step`) or tell the user",
		"only Koe has tools that alert them",
	} {
		if !strings.Contains(Instructions, rule) {
			t.Errorf("the instructions lack %q", rule)
		}
	}
	// What the instructions leave to create_plan is there: how a plan is
	// written, launched, answered and integrated.
	create, _ := Lookup("create_plan")
	for _, want := range []string{"plan_templates", "add_steps", "start_plan", "answer_step", "skip_step", "integrate_plan"} {
		if !strings.Contains(create.Description, want) {
			t.Errorf("create_plan's description no longer names %s, which the instructions leave to it", want)
		}
	}
}

// Every description fits its budget, so none is cut when Claude Code loads
// the tool up front and the catalogue does not grow back.
func TestDescriptionsFitTheirBudget(t *testing.T) {
	for _, tool := range Tools() {
		if n := utf8.RuneCountInString(tool.Description); n > maxToolDescription {
			t.Errorf("%s: description of %d characters, over %d", tool.Name, n, maxToolDescription)
		}
		var schema any
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		var walk func(path string, v any)
		walk = func(path string, v any) {
			switch n := v.(type) {
			case map[string]any:
				if d, ok := n["description"].(string); ok && utf8.RuneCountInString(d) > maxParamDescription {
					t.Errorf("%s.%s: description of %d characters, over %d", tool.Name, path, utf8.RuneCountInString(d), maxParamDescription)
				}
				for k, c := range n {
					walk(path+"/"+k, c)
				}
			case []any:
				for _, c := range n {
					walk(path, c)
				}
			}
		}
		walk("inputSchema", schema)
		for _, word := range []string{"CLAUDE.md"} {
			if strings.Contains(string(tool.InputSchema)+tool.Description, word) {
				t.Errorf("%s names %s: the tools are every agent's, so they say «the repo's instruction file for agents»", tool.Name, word)
			}
		}
	}
	guide, _ := Lookup("app_guide")
	if !strings.Contains(string(guide.InputSchema), "the engine does not know it") {
		t.Error("app_guide does not ask for the user's language")
	}
}

// Only the tools a role calls in most turns are loaded up front, each for
// that role: send_message for a session and Koe, and list_sessions for Koe.
// tools/list carries Claude Code's `_meta` key for them and nothing for the
// rest.
func TestAlwaysLoad(t *testing.T) {
	want := map[Role][]string{
		RoleStandard:       {"send_message"},
		RoleOrchestrator:   {"list_sessions", "send_message"},
		RoleWorker:         nil,
		RoleReviewer:       nil,
		RoleContractWriter: nil,
		"":                 {"send_message"},
	}
	for role, names := range want {
		var got []string
		for _, tool := range ForCaller(role, true) {
			data, err := json.Marshal(tool)
			if err != nil {
				t.Fatal(err)
			}
			marked := strings.Contains(string(data), `"_meta":{"anthropic/alwaysLoad":true}`)
			if marked != tool.AlwaysLoadFor(role) {
				t.Errorf("%s %s: _meta %v, AlwaysLoadFor %v", role, tool.Name, marked, tool.AlwaysLoadFor(role))
			}
			if marked {
				got = append(got, tool.Name)
			}
		}
		if !slices.Equal(got, names) {
			t.Errorf("%q loads up front %v, want %v", role, got, names)
		}
	}
	// The catalogue itself carries no _meta: ForCaller sets it on a copy.
	for _, tool := range Tools() {
		if tool.Meta != nil {
			t.Errorf("the catalogue's %s has _meta %v", tool.Name, tool.Meta)
		}
	}
}

func TestCheckArguments(t *testing.T) {
	tool, _ := Lookup("create_task")
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"title": "x"}, ""},
		{map[string]any{"title": "x", "unknown": 3.0}, ""},
		{map[string]any{}, "Missing required parameter: title"},
		{map[string]any{"title": nil}, "Missing required parameter: title"},
		{map[string]any{"title": 3.0}, "Invalid parameter 'title': expected a string, got an integer"},
	} {
		err := tool.CheckArguments(c.args)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("CheckArguments(%v) = %q, want %q", c.args, got, c.want)
		}
	}
	logs, _ := Lookup("webview_console_logs")
	if err := logs.CheckArguments(map[string]any{"limit": 20.0}); err != nil {
		t.Errorf("limit 20: %v", err)
	}
	if err := logs.CheckArguments(map[string]any{"limit": 2.5}); err == nil {
		t.Error("limit 2.5 passed as an integer")
	}
	know, _ := Lookup("knowledge")
	if err := know.CheckArguments(map[string]any{"action": "save", "tags": []any{"a"}}); err != nil {
		t.Errorf("tags: %v", err)
	}
	if err := know.CheckArguments(map[string]any{"action": "save", "tags": "a"}); err == nil {
		t.Error("tags as a string passed")
	}
	pause, _ := Lookup("pause_koe")
	if err := pause.CheckArguments(map[string]any{"paused": true}); err != nil {
		t.Errorf("pause_koe: %v", err)
	}
	if err := pause.CheckArguments(map[string]any{}); err == nil {
		t.Error("pause_koe without paused passed")
	}
	aq, _ := Lookup("answer_question")
	if err := aq.CheckArguments(map[string]any{"session": "web", "reason": "r", "answers": []any{"Sí", 2.0}}); err != nil {
		t.Errorf("answer_question: %v", err)
	}
	// A plan's number or its UUID (["integer", "string"]).
	answer, _ := Lookup("record_user_answer")
	for _, v := range []any{1.0, "HTTPS"} {
		if err := answer.CheckArguments(map[string]any{"id": "x", "option": v}); err != nil {
			t.Errorf("option %v: %v", v, err)
		}
	}
	if err := answer.CheckArguments(map[string]any{"id": "x", "option": true}); err == nil ||
		err.Error() != "Invalid parameter 'option': expected an integer or a string, got a boolean" {
		t.Errorf("option true: %v", err)
	}
	if got := NotAvailable("get_plan"); got != "Tool 'get_plan' is not available to this session." {
		t.Errorf("NotAvailable = %q", got)
	}
}

// Koe's role has no delegate: it sends with send_message and answers
// dialogs with answer_question, and keeps the tools of its mode, the inbox
// and the plans. No other role has delegate either.
func TestOrchestratorCatalogueHasNoDelegate(t *testing.T) {
	if _, ok := Lookup("delegate"); ok {
		t.Fatal("delegate is in the catalogue")
	}
	for _, role := range []Role{RoleStandard, RoleOrchestrator, RoleWorker, RoleReviewer, RoleContractWriter} {
		if _, ok := LookupForRole(role, "delegate"); ok {
			t.Errorf("%s has delegate", role)
		}
	}
	for _, name := range []string{"send_message", "record_user_answer", "pause_koe", "start_plan", "integrate_plan", "answer_question"} {
		if _, ok := LookupForRole(RoleOrchestrator, name); !ok {
			t.Errorf("Koe's role does not have %s", name)
		}
	}
	for _, tool := range ForRole(RoleOrchestrator) {
		for _, word := range []string{"delegate", "delegation", "rule ", "authorizes", "KoeCode · delegado"} {
			if strings.Contains(tool.Description, word) {
				t.Errorf("%s still speaks of %q: %s", tool.Name, word, tool.Description)
			}
		}
	}
}

// Each tool's permission is consistent: a tool that only reads has no
// effect, only delete_session is always asked of a session, and Koe is
// always asked about the MCP tools that write, which nothing allows and
// only Koe sees.
func TestPermissionsConsistent(t *testing.T) {
	for _, tool := range Tools() {
		p := tool.Permission
		if p.ReadOnly && p.Effect {
			t.Errorf("%s only reads and has an effect", tool.Name)
		}
		if p.KoeAsk && (p.ReadOnly || p.Allowed || p.KoeAllowed || !p.Effect) {
			t.Errorf("%s is always asked of Koe and %+v", tool.Name, p)
		}
	}
	if got := NamesWhere(func(p Permission) bool { return p.Ask }); !slices.Equal(got, []string{"delete_session"}) {
		t.Errorf("asked tools %v", got)
	}
	koeAsked := []string{"define_mcp_server", "remove_mcp_server", "set_mcp_server_enabled", "define_global_mcp_server", "remove_global_mcp_server"}
	if got := NamesWhere(func(p Permission) bool { return p.KoeAsk }); !slices.Equal(got, koeAsked) {
		t.Errorf("tools always asked of Koe %v", got)
	}
	for _, name := range koeMCP {
		if RoleStandard.Allows(name) || !RoleOrchestrator.Allows(name) {
			t.Errorf("%s: only Koe sees it", name)
		}
	}
	for _, name := range []string{"list_mcp_servers", "list_global_mcp_servers"} {
		if tool, _ := Lookup(name); !tool.Permission.ReadOnly {
			t.Errorf("%s asks", name)
		}
	}
}

// ask_user is listed only on request (the engine's AskUserEnv), to a
// session or Koe, never to a plan agent.
func TestAskUserOnlyOnRequest(t *testing.T) {
	for _, role := range []Role{RoleStandard, RoleOrchestrator} {
		if slices.Contains(names(ForRole(role)), AskUserTool) {
			t.Errorf("%s lists ask_user without asking", role)
		}
		if !slices.Contains(names(ForCaller(role, true)), AskUserTool) {
			t.Errorf("%s does not list ask_user when asked", role)
		}
	}
	for _, role := range []Role{RoleWorker, RoleReviewer, RoleContractWriter} {
		if slices.Contains(names(ForCaller(role, true)), AskUserTool) || role.Allows(AskUserTool) {
			t.Errorf("the plan agent %s may ask the user", role)
		}
	}
	tool, ok := Lookup(AskUserTool)
	if !ok || !tool.Permission.Allowed {
		t.Fatal("ask_user is not allowed without a permission prompt")
	}
}

// The web preview's texts ask for the localhost URL as it is and the server
// kept on localhost: the preview reaches this computer's loopback through
// the engine, so no text says a device changes the URL or asks to open the
// server to the network.
func TestWebPreviewTexts(t *testing.T) {
	open, ok := Lookup("open_webview")
	if !ok {
		t.Fatal("no open_webview")
	}
	for _, want := range []string{"pass a localhost URL as it is", "through KoeCode", "keep the server on localhost (no --host)", "Never use the LAN IP or .local name"} {
		if !strings.Contains(open.Description, want) {
			t.Errorf("open_webview's description lacks %q: %q", want, open.Description)
		}
	}
	nav, ok := Lookup("webview_navigate")
	if !ok {
		t.Fatal("no webview_navigate")
	}
	if !strings.Contains(string(nav.InputSchema), "its localhost URL as it is, which the preview reaches through KoeCode") {
		t.Errorf("webview_navigate's url: %s", nav.InputSchema)
	}
	all := Instructions
	for _, tool := range Tools() {
		all += tool.Description + string(tool.InputSchema)
	}
	for _, word := range []string{"rewrites", "allowedHosts", "disableHostCheck", "allowedDevOrigins", "all interfaces"} {
		if strings.Contains(all, word) {
			t.Errorf("a text of the catalogue says %q", word)
		}
	}
}

func TestPlanRoleDeliveryTool(t *testing.T) {
	for role := range planRoles {
		name := role.DeliveryTool()
		if name == "" || !role.Lists(name) || RoleStandard.Allows(name) || RoleOrchestrator.Allows(name) {
			t.Errorf("%s: invalid delivery tool %q", role, name)
		}
	}
}
