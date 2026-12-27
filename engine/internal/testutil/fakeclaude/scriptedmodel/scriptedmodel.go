// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package scriptedmodel is the scripted model (testutil/scriptedmodel) for
// the real Claude Code CLI: Anthropic's Messages API, Claude Code's tools
// and the environment and account file that run the CLI against it. The
// recordings run the same tools, permissions, questions and subagents
// every time, with no Anthropic account, no API key and no network.
//
// The CLI is pointed at it by ANTHROPIC_BASE_URL with a bearer token
// (ANTHROPIC_AUTH_TOKEN: an ANTHROPIC_API_KEY would make the CLI ask
// whether to use it), in a home of its own whose .claude.json says the
// onboarding is done and the project folder trusted (Env, AccountJSON).
package scriptedmodel

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

// Model is the scripted model.
type Model = sm.Model

// Call is one tool call of a scripted answer.
type Call = sm.Call

// New serves the model until the test ends; dir is the project folder its
// file tools write in. It returns the base URL for ANTHROPIC_BASE_URL
// (Env).
//
// Markers (in the last user message of the request):
//
//	[text]           a text answer in several chunks
//	[slow]           a long text answer, one chunk every 300 ms
//	[bash]           runs `curl -s -m 1 http://127.0.0.1:9/; echo hi` with
//	                 Bash: curl asks permission in every mode but
//	                 bypassPermissions (acceptEdits runs touch and the
//	                 other file commands without asking), and nothing
//	                 listens on that port
//	[bash2]          runs `touch one.txt` and `touch two.txt` in one answer
//	[write]          writes hello.txt with Write (a file change)
//	[question]       asks which color, Red or Blue (AskUserQuestion)
//	[task]           starts a general-purpose subagent (Agent) whose
//	                 prompt is [late-child]
//	[late-child]     the subagent's text answer, a second after it
//	                 starts: the CLI runs the subagent in the background,
//	                 and so it ends after the turn that started it on
//	                 every run, never at the same time
//	[child]          a subagent's text answer at once
//	[list-tasks]     calls the `koecode` MCP server's list_tasks
//	[fail]           answers HTTP 400
//	[run <command>]  runs <command> with Bash (the rest of the line)
//	[write-to <path>]
//	                 writes <path> with Write
//
// A request with no tools gets Title; after a tool's output it answers a
// short text ("Done."); a request with no marker gets a short text.
func New(t testing.TB, dir string) (*Model, string) {
	m, base := sm.New(t, sm.Messages, script(dir))
	// The CLI adds /v1/messages to its base URL.
	return m, strings.TrimSuffix(base, "/v1")
}

func script(dir string) sm.Script {
	write := func(path string) Call {
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		return Call{Name: "Write", Args: map[string]any{"file_path": path, "content": "hello\n"}}
	}
	return sm.Script{
		Title:   Title,
		Default: "Scripted summary.",
		Markers: []sm.Marker{
			sm.Run(Bash),
			sm.RunAs("[write-to ", write),
			sm.Fixed("[bash2]", sm.Calls(Bash("touch one.txt"), Bash("touch two.txt"))),
			sm.Fixed("[bash]", sm.Calls(Bash(AskingCommand))),
			sm.Fixed("[write]", sm.Calls(write("hello.txt"))),
			sm.Fixed("[question]", sm.Calls(Call{Name: "AskUserQuestion", Args: map[string]any{"questions": []any{map[string]any{
				"question":    "Which color do you prefer?",
				"header":      "Color",
				"multiSelect": false,
				"options": []any{
					map[string]any{"label": "Red", "description": "The warm one"},
					map[string]any{"label": "Blue", "description": "The cold one"},
				},
			}}}})),
			sm.Fixed("[list-tasks]", sm.Calls(Call{Name: "mcp__koecode__list_tasks", Args: map[string]any{}})),
			sm.Fixed("[late-child]", sm.Answer{Chunks: []string{"Hi from the subagent."}, Pause: time.Second}),
			sm.Fixed("[task]", sm.Calls(Call{Name: "Agent", Args: map[string]any{
				"description":   "Say hi",
				"prompt":        "[late-child] Say hi and stop.",
				"subagent_type": "general-purpose",
			}})),
		},
	}
}

// Title is the answer to a request with no tools (the CLI's title of a
// session, a compaction's summary).
const Title = "Scripted session"

// AskingCommand is [bash]'s command: one the CLI asks about.
const AskingCommand = "curl -s -m 1 http://127.0.0.1:9/; echo hi"

// Bash is a Bash call of cmd.
func Bash(cmd string) Call {
	return Call{Name: "Bash", Args: map[string]any{"command": cmd, "description": "Run " + cmd}}
}

// Env is the environment that runs the CLI against the model at baseURL
// (New), in home: no login, no API key dialog, and no connection but to
// the model (measured on 2.1.341: without the last two variables the CLI
// reaches api.anthropic.com, downloads.claude.ai, github.com and
// raw.githubusercontent.com, the last two for its official plugin
// marketplace).
func Env(baseURL, home string) []string {
	return []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"ANTHROPIC_BASE_URL=" + baseURL,
		"ANTHROPIC_AUTH_TOKEN=scripted",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"CLAUDE_CODE_DISABLE_OFFICIAL_MARKETPLACE_AUTOINSTALL=1",
	}
}

// AccountJSON is the home's .claude.json: the onboarding done (no theme
// dialog) and the project folders trusted (no folder-trust dialog), each
// with forward slashes, as the CLI spells a folder on Windows.
func AccountJSON(projects ...string) []byte {
	trusted := map[string]any{}
	for _, p := range projects {
		trusted[filepath.ToSlash(p)] = map[string]any{"hasTrustDialogAccepted": true}
	}
	b, _ := json.MarshalIndent(map[string]any{"hasCompletedOnboarding": true, "projects": trusted}, "", "  ")
	return b
}
