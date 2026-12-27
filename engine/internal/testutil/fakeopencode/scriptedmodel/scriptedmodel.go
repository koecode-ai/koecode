// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package scriptedmodel is the scripted model (testutil/scriptedmodel) for
// the real `opencode serve`: chat completions, OpenCode's tools and its
// config. The recordings and the provider's tests against the real binary
// run the same tools, permissions and questions every time, with no model
// account.
package scriptedmodel

import (
	"regexp"
	"strings"
	"testing"

	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

// Model is the scripted model.
type Model = sm.Model

// New serves the model until the test ends; dir is the project folder its
// tools use. It returns the base URL for the provider's options.
//
// Markers (the last user message):
//
//	[text]           a text answer in several chunks
//	[slow]           a long text answer, one chunk every 300 ms
//	[read]           reads notes.txt
//	[read-missing]   reads a file that does not exist
//	[bash]           runs `echo hi` with the shell tool (asks permission)
//	[bash2]          runs `echo one` and `echo two` in parallel (two
//	                 permissions at once)
//	[write]          writes hello.txt (asks permission)
//	[question]       asks which color, Red or Blue
//	[task]           starts a general subagent (the subagent tool), whose
//	                 prompt is [child]
//	[child]          the subagent's text answer
//	[fail]           answers HTTP 400
//	[run <command>]  runs <command> with the shell tool (the rest of the
//	                 line)
//	[write-to <path>] writes <path> (the rest of the line)
//	[delete-session] calls the `koecode` MCP server's delete_session
//	[list-tasks]     calls the `koecode` MCP server's list_tasks
//	[start-process]  calls the `koecode` MCP server's start_process
//
// After a tool result it answers a short text. Title requests (no tools)
// get a short text; a compaction's request, which carries the summary's
// template, gets the template filled (summary).
func New(t testing.TB, dir string) (*Model, string) {
	return sm.New(t, sm.ChatCompletions, script(dir))
}

func shell(cmd string) sm.Call {
	return sm.Call{Name: "shell", Args: map[string]any{"command": cmd}}
}

func script(dir string) sm.Script {
	return sm.Script{
		Title:   "Scripted session",
		Default: "Scripted summary.",
		Markers: []sm.Marker{
			{Marker: "<template>", Answer: summary},
			sm.Fixed("[read-missing]", sm.Calls(sm.Call{Name: "read", Args: map[string]any{"path": dir + "/missing.txt"}})),
			sm.Fixed("[read]", sm.Calls(sm.Call{Name: "read", Args: map[string]any{"path": dir + "/notes.txt"}})),
			sm.Run(shell),
			sm.RunAs("[write-to ", func(path string) sm.Call {
				return sm.Call{Name: "write", Args: map[string]any{"path": path, "content": "hello\n"}}
			}),
			sm.Fixed("[bash2]", sm.Calls(shell("echo one"), shell("echo two"))),
			sm.Fixed("[bash]", sm.Calls(shell("echo hi"))),
			sm.Fixed("[write]", sm.Calls(sm.Call{Name: "write", Args: map[string]any{"path": dir + "/hello.txt", "content": "hello\n"}})),
			sm.Fixed("[question]", sm.Calls(sm.Call{Name: "question", Args: map[string]any{"questions": []any{map[string]any{
				"question": "Which color do you prefer?",
				"header":   "Color",
				"options": []any{
					map[string]any{"label": "Red", "description": "The warm one"},
					map[string]any{"label": "Blue", "description": "The cold one"},
				},
			}}}})),
			sm.Fixed("[delete-session]", sm.Calls(sm.Call{Name: "koecode_delete_session", Args: map[string]any{"session": "Other"}})),
			sm.Fixed("[list-tasks]", sm.Calls(sm.Call{Name: "koecode_list_tasks", Args: map[string]any{}})),
			sm.Fixed("[start-process]", sm.Calls(sm.Call{Name: "koecode_start_process", Args: map[string]any{"session": "web"}})),
			sm.Fixed("[task]", sm.Calls(sm.Call{Name: "subagent", Args: map[string]any{
				"agent":       "general",
				"description": "Say hi",
				"prompt":      "[child] Say hi and stop.",
			}})),
		},
	}
}

// Provider and ID name the model in OpenCode's config: FullID is
// "scripted/model".
const (
	Provider = "scripted"
	ID       = "model"
	FullID   = Provider + "/" + ID
)

// Config is the part of OpenCode's config that runs everything with the
// model at baseURL: its provider, and it as the model and the small model.
func Config(baseURL string) map[string]any {
	return map[string]any{"provider": ProviderConfig(baseURL), "model": FullID, "small_model": FullID}
}

// ProviderConfig is the `provider` entry of OpenCode's config for the
// model at baseURL.
func ProviderConfig(baseURL string) map[string]any {
	return map[string]any{Provider: map[string]any{
		"npm":     "@ai-sdk/openai-compatible",
		"name":    "Scripted",
		"options": map[string]any{"baseURL": baseURL, "apiKey": "none"},
		"models": map[string]any{ID: map[string]any{
			"name": "Scripted model", "tool_call": true,
			"limit": map[string]any{"context": 200000, "output": 8000},
		}},
	}}
}

// placeholder is a blank of the summary's template: «[what goes here]».
var placeholder = regexp.MustCompile(`\[[^\]]*\]`)

// summary answers a compaction's request with its own template
// (<template>…</template>), every blank filled with «(none)»: OpenCode 2
// takes a summary only with the template's sections.
func summary(prompt string) sm.Answer {
	_, rest, _ := strings.Cut(prompt, "<template>")
	tmpl, _, _ := strings.Cut(rest, "</template>")
	return sm.Text(strings.TrimSpace(placeholder.ReplaceAllString(tmpl, "(none)")))
}
