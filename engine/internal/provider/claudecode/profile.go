// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/term"
)

// claudeProfile is Claude Code's profile (tuihooks.Profile): its launch
// (launch), its hooks in the --settings file (hookInstall) with its event
// table (HookEvents, read on each call), its in-place restarts and answers
// (hooks.go), how its hooks read (translate.go), its reports
// (programstatus.go), its requests paired by content, its replies cleaned
// of its API errors' wrapping, and the person reached in its terminal:
// prompts, answers and the cancel typed with its measured keys
// (PermissionKeys, QuestionKeys), and its own AskUserQuestion.
//
// Its hooks become provider events (tuihooks.Translator), with how they read:
// its tools, the messages it takes as prompts, its error codes, its in-place
// restarts, and the hooks only it has (claudeHooks). Its work thread
// (thread.go) is its tools' kinds and locations, a Bash call's output and its
// TodoWrite as the turn's plan, from the hooks, and its thinking blocks as
// thoughts, from its transcript. What the events do not say as one might
// expect:
//   - processing_finished is never held until the final message is read: the
//     session emits that message from the Stop hook when the transcript has
//     not given it yet (tuihooks.FinalReply).
//   - subagent_activity cards are not built; only subagent_started /
//     subagent_finished are.
//   - files_modified comes from the file tools' results, not from Git.
//
// What the shared hooks carry from Claude Code: a Stop's background_tasks
// from CLI 2.1.330, and since 2.1.325 an automatic compaction may run in
// the background, so a Stop comes after a PreCompact and PostCompact maybe
// turns later.
func claudeProfile() *tuihooks.Profile {
	return &tuihooks.Profile{
		App:          claudeApp,
		AtRest:       claudeAtRest,
		WentOnGrants: true,
		Launch:       launch,
		Hooks:        hookInstall,
		Events:       HookEvents,
		Restarts:     inPlaceRestarts,
		Answers:      hookAnswers,
		Translation: tuihooks.Translation{
			FailureCauses: apiErrorCauses,
			Prompt:        claudePrompt,
			Permission:    permissionMessage,
			Question:      question,
			Diff:          diffData,
			Files:         modifiedFiles,
			Kind:          toolKind,
			Locations:     toolLocations,
			Output:        commandOutput,
			Launch:        childLaunch,
			Plan:          todoPlan,
			OwnHooks:      claudeHooks,
		},
		Requests:       tuihooks.PairByContent,
		UnpairedPrefix: unpairedPrefix,
		InTurnLimit:    maxInTurnContext,
		CleanReply:     CleanAPIErrorMessage,
		Prompt:         tuihooks.ChannelTerminal,
		Permission:     tuihooks.ChannelTerminal,
		Cancel:         tuihooks.ChannelTerminal,
		Questions:      tuihooks.QuestionsOwnTool,
		Keys:           tuihooks.TerminalKeys{Permission: PermissionKeys, Question: QuestionKeys},
	}
}

// launch is the CLI of a session (BuildCommand), labelled with the
// session's id: --resume or --session-id, --name the session's native
// address, its --settings file, the `koecode` MCP server inline and the
// project's own servers in the session's file (--mcp-config,
// writeMCPConfig), the engine's prompt blocks after the system prompt, the
// knowledge base's plugin folders, the session's mode, model and effort,
// the engine's folder first on its PATH, and the session's first prompt
// unless it resumes.
func launch(in tuihooks.LaunchInput) (term.Spec, error) {
	cfg := in.Config
	mcpConfig, err := tuihooks.MCPConfigJSON(cfg.KoeCodeMCP)
	if err != nil {
		return term.Spec{}, err
	}
	enginePath, err := selfcmd.EnginePathDir()
	if err != nil {
		return term.Spec{}, err
	}
	mcpFile, err := writeMCPConfig(cfg)
	if err != nil {
		return term.Spec{}, err
	}
	initial := ""
	if in.Resume == "" {
		initial = cfg.InitialPrompt
	}
	return BuildCommand(CommandConfig{
		Cwd:             cfg.Cwd,
		ResumeSessionID: in.Resume,
		NewSessionID:    in.New,
		Name:            nativeName(cfg),
		MCPConfig:       mcpConfig,
		MCPConfigFile:   mcpFile,
		SystemPrompt:    agenttext.ClaudeCode.Compose(cfg.SystemPrompt, cfg.DisableCommitAttribution, cfg.PromptBlocks),
		PluginDirs:      cfg.KnowledgeDirs,
		PermissionMode:  cfg.PermissionMode,
		Model:           cfg.Model,
		Effort:          cfg.Effort,
		SettingsPath:    in.HookFile,
		EnginePath:      enginePath,
		InitialPrompt:   initial,
		Executable:      in.Executable,
		Shell:           in.Shell,
		Env:             in.Env,
	}).Spec(cfg.SessionID), nil
}
