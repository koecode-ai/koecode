// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package realtests

// Tests are the real tests, each agent's in the order to run them: those
// that spend no quota first, then the cheapest. A test of this package
// keeps the list in step with the module: every test of a real agent's
// build tag (*_real) or that calls Start is here, and every one here
// exists.
var Tests = []Test{
	{Agent: "claude", Package: "./e2e/", Name: "TestE2EClaudePlan", Tag: "claude_real", Prompts: 2, Sees: "A scripted print worker tests, commits and delivers a plan step"},
	{Agent: "codex", Package: "./e2e/", Name: "TestE2ECodexPlan", Tag: "codex_real", Prompts: 2, Sees: "A scripted Codex worker tests, commits and delivers a plan step"},
	{Agent: "codex", Package: "./e2e/", Name: "TestE2ECodexAlwaysAsks", Tag: "codex_real", Prompts: 2, Sees: "delete_session waits for the user in the automatic mode, once"},
	{Agent: "codex", Package: "./e2e/", Name: "TestE2ECodexTerminal", Tag: "codex_real", Sees: "The agent terminal joins the session before its first turn"},
	// Claude Code, on the account the CLI is signed in with (haiku where
	// the test picks the model).
	claude("./internal/provider/claudecode/", "TestRealClaudeReportsFolderTrust", 0,
		"the CLI asks for the Program Status Protocol and reports its folder-trust dialog with the phrases dialogs.go reads"),
	claude("./internal/provider/claudecode/", "TestHooksCoexistWithProject", 1,
		"the engine's hooks and the project's own fire together on a signed-in CLI, and the project's settings do not change"),
	claude("./internal/session/", "TestRealClaudeLongPrompt", 1,
		"a 3,000-character prompt typed into the TUI reaches the transcript whole, without a pasted-content wrapper"),
	claude("./internal/session/", "TestRealClaudePromptStartsStoppedSession", 2,
		"a device's prompt to a stopped session starts it, continues its conversation and opens a turn of the user's"),
	claude("./internal/session/", "TestRealClaudeTurns", 6,
		"the prompt ids of a prompt typed mid-turn and of one typed at the Stop, and a manual /compact's hooks"),
	claude("./cmd/koecode/", "TestRunRealClaude", 2,
		"`koecode run` in a terminal: a Bash permission answered there, the run's log, the terminal restored"),
	{Agent: "claude", Package: "./internal/session/", Name: "TestRecordClaudeCancels", Env: recordClaude, Quota: true, Prompts: 23,
		Sees: "records the cancel cases (testdata/interrupt) on the real model: what an Escape does at each point of a turn"},

	// Codex, against the scripted model: no account and no quota.
	codex("TestRealReplyWhole", 1, "a reply reaches the session whole"),
	codex("TestRealPlanModeDoesNotWrite", 3, "plan mode writes nothing and asks nothing"),
	codex("TestRealCommandOnceAndAlways", 4, "a command approved once and always; always is remembered"),
	codex("TestRealFileChangeAllowed", 1, "a file change approved outside the project"),
	codex("TestRealPermissionReject", 3, "rejected approvals end the turn and the session takes the next prompt"),
	codex("TestRealSeveralApprovals", 1, "two approvals in a row in one turn"),
	codex("TestRealEscalation", 1, "a command that asks to leave the sandbox"),
	codex("TestRealEscalationAcceptEdits", 1, "the same in acceptEdits"),
	codex("TestRealPlanAgentBuildsAndTests", 1, "a plan agent builds and tests with no sandbox and its job's environment"),
	codex("TestRealSymlinkProject", 4, "a project folder reached through a symlink"),
	codex("TestRealSubagent", 1, "a subagent's thread on the same connection"),
	codex("TestRealCancel", 2, "a cancel, and the next turn"),
	codex("TestRealResume", 2, "a thread resumed by a new server"),
	codex("TestRealAgentTerminal", 3, "Codex's own TUI on the session's thread before its first turn, and the engine's policy after another client's turn"),
	codex("TestRealUserMCPServer", 1, "a repository MCP server of the session reaches Codex without its config.toml, and one turned off does not"),
	codex("TestRealAutoWritesAndReads", 3, "Auto writes and reads in the project without asking"),
	codex("TestRealAutoNetwork", 4, "Auto's reviewer and the sandbox's network, denied as a structured rejection"),
	codex("TestRealNetworkStart", 0, "the start without network is bounded"),
	codex("TestRealNetworkTurn", 4, "a turn whose model cannot be reached ends within bound"),

	// OpenCode, against the scripted model: no account and no quota.
	opencode("TestRealReplyWhole", 1, "a reply reaches the session whole"),
	opencode("TestRealPlanModeDoesNotWrite", 1, "plan mode writes nothing"),
	opencode("TestRealBashOnceAndAlways", 3, "a command approved once and always"),
	opencode("TestRealPermissionReject", 2, "a rejected permission, and the next turn"),
	opencode("TestRealQuestion", 2, "a question answered, and one more"),
	opencode("TestRealSubagent", 1, "a subagent"),
	opencode("TestRealCompact", 3, "/compact between two turns"),
	opencode("TestRealClear", 3, "/clear starts a new conversation"),
	opencode("TestRealEventStreamCut", 1, "a cut event stream comes back"),
	opencode("TestRealKoeCodeAskTools", 12, "which KoeCode tools ask, in each mode, for Koe and for a session"),
	opencode("TestRealBypassAsksNothing", 2, "bypass asks nothing"),

	// Qwen Code in its own terminal, against the scripted model: no account
	// and no quota.
	{Agent: "qwen", Package: "./internal/provider/qwen/", Name: "TestRealQwenTUI", Tag: "qwen_real", Prompts: 8,
		Sees: "Qwen Code's terminal on the real CLI: a reply, a permission refused and one allowed from the input file, " +
			"a Ctrl+C, /clear, a resume, and the fallback to ACP with its hooks off within a short start bound"},
	{Agent: "qwen", Package: "./internal/provider/qwen/", Name: "TestRealQwenAuto", Tag: "qwen_real", Prompts: 1, Sees: "Auto asks when classification is unavailable and respects a refusal"},
	{Agent: "qwen", Package: "./internal/provider/qwen/", Name: "TestRealQwenMissingResume", Tag: "qwen_real", Sees: "An unknown conversation falls back to ACP"},
	{Agent: "opencode", Package: "./e2e/", Name: "TestE2EOpenCodePlan", Tag: "opencode_real", Prompts: 2, Sees: "A scripted plan worker tests and commits its change and calls finish_step"},
	{Agent: "qwen", Package: "./e2e/", Name: "TestE2EQwenPlan", Tag: "qwen_real", Prompts: 2, Sees: "A scripted plan worker tests and commits its change and calls finish_step"},

	// The ACP agents, each with the sign-in the user made with its CLI.
	acp("gemini", "TestRealGemini"),
	acp("copilot", "TestRealCopilot"),
	{Agent: "copilot", Package: acpPackage, Name: "TestRealCopilotPlanAgent", Tag: "acp_real", Quota: true, Prompts: 1, Sees: "plan shell command and manual resume in a fresh provider"},
	{Agent: "copilot", Package: "./internal/provider/builtin/", Name: "TestRealCopilotTerminal", Tag: "acp_real", Quota: true, Prompts: 1, Sees: "terminal tool, response model and Stop ordering on macOS"},
	acp("antigravity", "TestRealAntigravity"),
	{Agent: "antigravity", Package: acpPackage, Name: "TestRealAntigravityEdits", Tag: "acp_real", Quota: true, Prompts: 1, Sees: "accept-edits changes a workspace file without a permission request"},
	{Agent: "antigravity", Package: "./e2e/", Name: "TestE2EAntigravityPlan", Tag: "acp_real", Quota: true, Prompts: 2, Sees: "one worker closes a real plan step over MCP, including at most one delivery reminder"},
	{Agent: "antigravity", Package: acpPackage, Name: "TestRealAntigravityPlanAgent", Tag: "acp_real", Quota: true, Prompts: 3,
		Sees: "a worker edits, tests and commits, then a new process resumes in manual mode with the same permissions as a fresh conversation"},
	{Agent: "antigravity", Package: "./e2e/", Name: "TestE2EAntigravityRestart", Tag: "acp_real", Quota: true, Prompts: 3,
		Sees: "manual chat across a private engine restart on macOS, usage, MCP permission and cancellation"},
	acp("grok", "TestRealGrok"),
	acp("qwen", "TestRealQwen"),
	acp("goose", "TestRealGoose"),
	acp("kimi", "TestRealKimi"),
	acp("mistral-vibe", "TestRealMistralVibe"),
	acp("cline", "TestRealCline"),
	acp("kiro", "TestRealKiro"),
	acp("junie", "TestRealJunie"),
	acp("auggie", "TestRealAuggie"),
	{Agent: "grok", Package: acpPackage, Name: "TestRealGrokPlanAgent", Tag: "acp_real", Quota: true, Prompts: 1,
		Sees: "as a plan agent Grok writes through the engine's fs/*: its write outside its folder is refused"},
}

func claude(pkg, name string, prompts int, sees string) Test {
	return Test{Agent: "claude", Package: pkg, Name: name, Env: realClaude, Quota: prompts > 0, Prompts: prompts, Sees: sees}
}

func codex(name string, prompts int, sees string) Test {
	return Test{Agent: "codex", Package: "./internal/provider/codex/", Name: name, Tag: "codex_real", Prompts: prompts, Sees: sees}
}

func opencode(name string, prompts int, sees string) Test {
	return Test{Agent: "opencode", Package: "./internal/provider/opencode/", Name: name, Tag: "opencode_real", Prompts: prompts, Sees: sees}
}

const acpPackage = "./internal/provider/acp/"

// acp is the test of one turn of an ACP agent, signed in.
func acp(agent, name string) Test {
	return Test{Agent: agent, Package: acpPackage, Name: name, Tag: "acp_real", Quota: true, Prompts: 1,
		Sees: "the start with the user's sign-in (or the login it asks for), the capabilities it announces and one turn on its real model"}
}
