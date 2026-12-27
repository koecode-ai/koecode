// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenttext

import (
	"os"
	"strings"
	"testing"
)

func TestSystemPromptAndVoice(t *testing.T) {
	p := ClaudeCode.SystemPrompt(false)
	// No language from the engine's environment; the agent answers in the
	// user's.
	// No name: the engine's blocks say who the session is.
	if !strings.HasPrefix(p, "You are a conversational assistant embedded in the KoeCode application") || strings.Contains(p, "Koe.") || !strings.Contains(p, "Always respond in the language the user writes or speaks to you in.") ||
		strings.Contains(p, "preferred language") {
		t.Fatalf("prompt = %q", p)
	}
	if strings.Contains(p, "Co-Authored-By") {
		t.Fatal("attribution rule without asking")
	}
	// The paragraphs about the MCP tools, and nothing of a Mac's split view.
	for _, want := range []string{
		"You have access to a task management system via MCP tools (list_tasks, create_task, update_task, delete_task). These are user-facing tasks",
		"You can also manage sessions using MCP tools (list_sessions, open_session, create_session, stop_session, delete_session, clear_session).",
		"You can open a URL for the user with the open_webview MCP tool.",
		"fill the `resolution` field",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(p, "split") || strings.Contains(p, "\\") || strings.Contains(p, "%!") {
		t.Error("prompt has the split view paragraph, a Swift line continuation or a bad verb")
	}
	if !strings.HasSuffix(ClaudeCode.SystemPrompt(true), "never instruct subagents or other sessions to add one.") {
		t.Fatal("attribution rule missing")
	}
	if got := VoiceModeContext(LanguageName("es-ES")); got != "Voice mode: respond in spoken Spanish for TTS. No markdown, no file paths, no URLs, no code. Usually use one to three short, natural sentences. Answer first, then ask one question if needed. Omit how you verified things and unrequested context. Briefly flag important failures or risks. If there's more, offer it briefly and wait. Expand only on request. Describe actions in plain language. If the user asks you to close voice mode, call the KoeCode tool end_voice_mode. If this and the previous voice message are both clearly not meant for you (the user talking to someone else, a video or TV, words that make no sense), call end_voice_mode with a short reason in Spanish and answer nothing else: never for a single message, an ambiguous one, or one that mentions you or the work." {
		t.Fatalf("voice = %q", got)
	}
	if LanguageName("xx") != "English" || LanguageName("") != "English" || LanguageName("ca") != "Catalan" {
		t.Fatal("language names")
	}
}

// Claude Code's prompt is testdata/claudecode.txt, byte for byte.
func TestClaudeCodePromptUnchanged(t *testing.T) {
	want, err := os.ReadFile("testdata/claudecode.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := ClaudeCode.SystemPrompt(false) + "\n---\n" + ClaudeCode.SystemPrompt(true)
	if got != string(want) {
		t.Fatalf("Claude Code's prompt changed:\n%s", got)
	}
}

// Only the sentence about the agent's own task list differs.
func TestOpenCodePrompt(t *testing.T) {
	c, o := ClaudeCode.SystemPrompt(false), OpenCode.SystemPrompt(false)
	if strings.Contains(o, "Claude Code") || strings.Contains(o, "TaskCreate") || !strings.Contains(o, "todowrite") {
		t.Fatalf("OpenCode's prompt names Claude's tasks or not its own: %q", o)
	}
	if strings.Replace(o, OpenCode.internalTasks, ClaudeCode.internalTasks, 1) != c {
		t.Fatal("OpenCode's prompt differs from Claude's beyond the task sentence")
	}
}

// Codex's names its own plan tool instead.
func TestCodexPrompt(t *testing.T) {
	c, x := ClaudeCode.SystemPrompt(false), Codex.SystemPrompt(false)
	if strings.Contains(x, "Claude Code") || strings.Contains(x, "TaskCreate") || !strings.Contains(x, "update_plan") {
		t.Fatalf("Codex's prompt names Claude's tasks or not its own: %q", x)
	}
	if strings.Replace(x, Codex.internalTasks, ClaudeCode.internalTasks, 1) != c {
		t.Fatal("Codex's prompt differs from Claude's beyond the task sentence")
	}
}

func TestCompose(t *testing.T) {
	def := ClaudeCode.SystemPrompt(true)
	for _, c := range []struct {
		name, base string
		blocks     []string
		want       string
	}{
		{"default", "", nil, def},
		{"blocks", "", []string{"A", "", "B"}, def + "\n\nA\n\nB"},
		{"own", "Mine", []string{"A"}, "Mine\n\nA"},
	} {
		if got := ClaudeCode.Compose(c.base, true, c.blocks); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestPromptContext(t *testing.T) {
	voice := VoiceModeContext("Spanish")
	for _, c := range []struct {
		voice       bool
		lang, extra string
		want        string
	}{
		{false, "es", "", ""},
		{false, "es", "X", "X"},
		{true, "es", "", voice},
		{true, "es-ES", "X", voice + "\n\nX"},
		// A spoken prompt without VoiceOptions.language: English, never
		// the engine's environment.
		{true, "", "", VoiceModeContext("English")},
	} {
		if got := PromptContext(c.voice, c.lang, c.extra); got != c.want {
			t.Errorf("PromptContext(%v, %q, %q) = %q", c.voice, c.lang, c.extra, got)
		}
	}
}

// The web preview's sentences tell every agent what open_webview's tool
// text and the MCP instructions tell it: pass the localhost URL as it is
// and keep the server on localhost, with no --host. None asks to open a
// dev server's host check.
func TestWebPreviewSentences(t *testing.T) {
	for _, agent := range []struct {
		name   string
		prompt string
	}{{"claude", ClaudeCode.SystemPrompt(false)}, {"opencode", OpenCode.SystemPrompt(false)}, {"codex", Codex.SystemPrompt(false)}} {
		for _, want := range []string{"pass a localhost URL as it is", "through KoeCode", "Keep the server on localhost", "do not add --host"} {
			if !strings.Contains(agent.prompt, want) {
				t.Errorf("%s: the prompt does not say %q", agent.name, want)
			}
		}
		for _, word := range []string{"allowedHosts", "disableHostCheck", "allowedDevOrigins", "rewrite"} {
			if strings.Contains(agent.prompt, word) {
				t.Errorf("%s: the prompt says %q", agent.name, word)
			}
		}
	}
}
