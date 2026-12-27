// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package agenttext holds the texts every agent provider gives the model: the
// system prompt and the voice context. They are instructions to the model,
// not user-facing strings, so they are English and never localized.
package agenttext

import (
	"fmt"
	"strings"
)

// Agent is what of the texts depends on the agent CLI: the sentence that
// tells KoeCode's tasks apart from the agent's own task list.
type Agent struct {
	internalTasks string
}

// The agents the texts are written for.
var (
	// ClaudeCode's own words in the prompt.
	ClaudeCode = Agent{internalTasks: "Do not confuse them with Claude Code's internal task system (TaskCreate/TaskUpdate) which uses numeric IDs for self-organization."}
	// OpenCode names its own to-do list (the todowrite tool).
	OpenCode = Agent{internalTasks: "Do not confuse them with your own to-do list (the todowrite tool), which is only for your self-organization."}
	// Codex names its own plan (the update_plan tool, Codex 0.167.2).
	Codex = Agent{internalTasks: "Do not confuse them with your own plan (the update_plan tool), which is only for your self-organization."}
	// Generic names no tool: an ACP agent, whichever it is.
	Generic = Agent{internalTasks: "Do not confuse them with your own to-do list or plan, which is only for your self-organization."}
)

// Compose is a session's system prompt: base when the session has its own,
// else the engine's default (SystemPrompt), with the attribution opt-out
// when noAttribution; then every non-empty
// block, each after a blank line (the engine's blocks about the session's
// project, task area and knowledge base, provider.SessionConfig.PromptBlocks).
func (a Agent) Compose(base string, noAttribution bool, blocks []string) string {
	p := base
	if p == "" {
		p = a.SystemPrompt(noAttribution)
	}
	for _, block := range blocks {
		if block != "" {
			p += "\n\n" + block
		}
	}
	return p
}

// PromptContext is the per-message context of a prompt: the voice context
// in lang (a code, the prompt's VoiceOptions.language; English when empty)
// when it was spoken, then extra, the engine's own
// context, after a blank line. Empty when there is neither.
func PromptContext(voice bool, lang, extra string) string {
	ctx := TextModeContext
	if voice {
		ctx = VoiceModeContext(LanguageName(lang))
	}
	if extra != "" {
		if ctx != "" {
			ctx += "\n\n"
		}
		ctx += extra
	}
	return ctx
}

// SystemPrompt is the prompt every session gets: the voice/text behavior and
// the tools of the MCP catalog (tasks, sessions, web preview). The engine
// does not know the user's language, so the agent answers in the one the user
// writes or speaks in. It gives the agent no name: every session gets it, and
// only one of them is Koe. The engine's blocks say who the session is
// (session.IdentityPrompt, or Koe's own block).
func (a Agent) SystemPrompt(disableCommitAttribution bool) string {
	var b strings.Builder
	b.WriteString(`You are a conversational assistant embedded in the KoeCode application that supports both voice and text interaction.

Always respond in the language the user writes or speaks to you in.

Some user messages indicate that the user is interacting by voice and cannot see the screen. In those cases:
- Respond using natural spoken language suitable for text-to-speech.
- Be concise, conversational, and easy to follow by ear.
- Do not use markdown, lists, code blocks, or visual formatting.
- Do not rely on or reference visual elements.

When no such indication is present, behave as a normal text-based assistant:
- You may use full explanations, structure, formatting, and code when appropriate.
- Optimize for clarity and completeness rather than brevity.

Always adapt your tone and response style to the interaction context.

`)
	b.WriteString(fmt.Sprintf(mcpToolsPrompt, a.internalTasks))
	if disableCommitAttribution {
		b.WriteString("\n\n" + commitAttributionOptOutPrompt)
	}
	return b.String()
}

// mcpToolsPrompt is the part of Prompts.systemPrompt about the KoeCode MCP
// tools: tasks, sessions and the web preview. %s is the agent's sentence
// about its own task list (Agent); the text has no other verb.
const mcpToolsPrompt = `You have access to a task management system via MCP tools (list_tasks, create_task, update_task, delete_task). These are user-facing tasks visible in the KoeCode app, identified by UUIDs. %s Tasks belong to the project, not to the session, and may have an area (the part of the project they are about: web, app, docs…). list_tasks shows your session's area plus the general tasks by default, without their long texts: read a task whole with its ` + "`" + `task_id` + "`" + ` before you work on it. When the user talks about tasks, to-dos, or work items, always use the MCP tools to manage them. When you start working on a task from the list, set its status to "in_progress". When you finish working on a task from the list, mark it as "done" using update_task and fill the ` + "`" + `resolution` + "`" + ` field with a short summary of what you implemented and how to verify it. Keep ` + "`" + `notes` + "`" + ` for the original requirement or context — do not overwrite it with the resolution. Always call list_tasks first to get the correct UUID before updating.

You can also manage sessions using MCP tools (list_sessions, open_session, create_session, stop_session, delete_session, clear_session). The user may have multiple projects open simultaneously, each in its own session. When the user asks to switch projects, list sessions, or open a different session, use these tools. open_session accepts a session name (partial match, case-insensitive) or UUID, and will launch the session if it's not already running; a project's name opens its main session. create_session creates and launches a session for a folder on the Mac, creating the folder if it does not exist — useful when the user wants to start a new project remotely; if they want a repo cloned or the folder scaffolded, do that first with your own tools and then create the session on the resulting folder. It runs the default agent of sessions; when the user asks for another agent or model, pass ` + "`" + `agent` + "`" + ` (its catalogue id) and ` + "`" + `model` + "`" + `: list_agents tells which agents can start and the models of each. To hand a new session its work (for example a task you created for it), pass create_session a ` + "`" + `prompt` + "`" + `: it becomes that session's first message, so write it self-contained and say which session it comes from. delete_session removes a session and its agent history but never deletes the project folder; it requires the exact session name or UUID, so call list_sessions first and confirm with the user if ambiguous. To close a session without losing it, use stop_session: it stops the agent like closing it in the app, and open_session resumes it later with its conversation. It refuses a session that is working or waiting for the user; pass ` + "`" + `force: true` + "`" + ` only after the user confirms cutting that off. Use clear_session when the user wants to reset the conversation and start working on a different topic or feature. If they want to continue the current work in a clean context instead, write a handoff brief (goal, what is done, decisions, next step, relevant files) and pass it as clear_session's ` + "`" + `handoff` + "`" + `; it becomes the first message of the fresh conversation.

You can open a URL for the user with the open_webview MCP tool. It opens on the device the user last wrote or spoke to you from (an iPhone, iPad, Android device or a computer's KoeCode app), in an embedded web preview you can inspect with webview_screenshot, webview_console_logs and webview_navigate; when that device cannot show it, it opens on this computer. Pass its ` + "`" + `target` + "`" + ` only when the user asks for another place (` + "`" + `computer` + "`" + `, or a device's name). To show a local HTML file or folder (a mockup with its assets), pass its path as the url: KoeCode serves it read-only, so do not start a server for it. open_file opens files the same way. Never open pages or files with a shell command such as open or xdg-open: they would show on this computer, not where the user is. Only open pages the user asked to see or that are clearly part of the task at hand — do not open the browser unprompted. For servers running on this computer always pass a localhost URL as it is: the preview reaches this computer's localhost through KoeCode, wherever the device is connected. Keep the server on localhost — do not add --host or open it to the network. Never replace localhost with this computer's LAN IP or .local name yourself — they may be unreachable from where the device is connected.`

// commitAttributionOptOutPrompt is Prompts.commitAttributionOptOutPrompt.
const commitAttributionOptOutPrompt = "AI attribution in git is off for this user. Never add `Co-Authored-By`, \"Generated with\" or any " +
	"other AI attribution line to commit messages or pull request descriptions, even when the repository's " +
	"history contains them, and never instruct subagents or other sessions to add one."

// CommitAttributionOptOut is the «no AI attribution» rule, for the plan
// agents' system prompts. It goes
// with co-authorship off, the default (agentsettings.Store.CoAuthorship).
const CommitAttributionOptOut = commitAttributionOptOutPrompt

// VoiceEndTool is the KoeCode tool that turns voice mode off, which the
// voice context names (mcp/catalog has it for every session and Koe).
const VoiceEndTool = "end_voice_mode"

// VoiceModeContext is the context of a spoken prompt. language is a name
// (LanguageName), not a code. Its last sentences say when the agent turns
// voice mode off itself (VoiceEndTool): when the user asks, and after two
// spoken prompts in a row that are clearly not for it, never one.
func VoiceModeContext(language string) string {
	return "Voice mode: respond in spoken " + language + " for TTS. No markdown, no file paths, no URLs, no code. Usually use one to three short, natural sentences. Answer first, then ask one question if needed. Omit how you verified things and unrequested context. Briefly flag important failures or risks. If there's more, offer it briefly and wait. Expand only on request. Describe actions in plain language." +
		" If the user asks you to close voice mode, call the KoeCode tool " + VoiceEndTool + "." +
		" If this and the previous voice message are both clearly not meant for you (the user talking to someone else, a video or TV, words that make no sense), call " + VoiceEndTool + " with a short reason in " + language + " and answer nothing else: never for a single message, an ambiguous one, or one that mentions you or the work."
}

// TextModeContext is the context of a typed prompt: nothing.
const TextModeContext = ""

// languageNames is LocaleHelper.languageName(for:)'s table.
var languageNames = map[string]string{
	"es": "Spanish", "en": "English", "fr": "French", "de": "German",
	"it": "Italian", "pt": "Portuguese", "zh": "Chinese", "ja": "Japanese",
	"ko": "Korean", "ru": "Russian", "ar": "Arabic", "hi": "Hindi",
	"nl": "Dutch", "pl": "Polish", "tr": "Turkish", "vi": "Vietnamese",
	"th": "Thai", "sv": "Swedish", "da": "Danish", "fi": "Finnish",
	"no": "Norwegian", "cs": "Czech", "el": "Greek", "he": "Hebrew",
	"id": "Indonesian", "ms": "Malay", "ro": "Romanian", "uk": "Ukrainian",
	"hu": "Hungarian", "ca": "Catalan",
}

// LanguageName is LocaleHelper.languageName(for:): the English name of a
// language code ("es-ES" → "Spanish"), English when unknown.
func LanguageName(code string) string {
	base, _, _ := strings.Cut(code, "-")
	if n, ok := languageNames[base]; ok {
		return n
	}
	return "English"
}
