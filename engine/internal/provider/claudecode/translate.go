// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// claudePrompt is a UserPromptSubmit's prompt as Claude Code takes it,
// unwrapped of any <pasted_content>: a message of the messaging channel
// (its own transcript is the one source of peer messages), a message the
// user did not write (injectedPrompt), or the person's prompt.
func claudePrompt(raw string) tuihooks.Prompt {
	prompt := UnwrapPasted(raw)
	p := tuihooks.Prompt{Text: prompt}
	kind, body, from := injectedPrompt(prompt)
	switch {
	case isChannelText(prompt):
		p.Background = true
	case kind != injectedNone:
		p.Background = true
		p.Peer = &tuihooks.PeerPrompt{Kind: injectedSender(kind), Body: body, From: from}
	}
	return p
}

// sendMessageToolName is the CLI's cross-session messaging tool.
const sendMessageToolName = "SendMessage"

// permissionMessage is what a permission request says: the CLI's message, or
// a summary of the call.
func permissionMessage(tool string, input json.RawMessage, message string) koewire.Text {
	if message != "" {
		return texts.PermissionMessage(message)
	}
	var in map[string]any
	if len(input) == 0 || json.Unmarshal(input, &in) != nil || in == nil {
		return texts.PermissionRequired(tool)
	}
	switch tool {
	case "Bash":
		if cmd, ok := in["command"].(string); ok {
			return texts.PermissionRun(cmd)
		}
		return texts.PermissionRunBash()
	case "Write":
		if p, ok := in["file_path"].(string); ok {
			return texts.PermissionWrite(filepath.Base(p))
		}
		return texts.PermissionWriteFile()
	case "Edit":
		if p, ok := in["file_path"].(string); ok {
			return texts.PermissionEdit(filepath.Base(p))
		}
		return texts.PermissionEditFile()
	}
	return texts.PermissionRequired(tool)
}

// question is the question of a permission request of the CLI's
// AskUserQuestion, nil for any other tool.
func question(tool string, input json.RawMessage) *koewire.Question {
	if tool != provider.QuestionTool {
		return nil
	}
	return parseQuestion(input)
}

// parseQuestion are the questions of the tool's input
// (provider.ParseQuestions).
func parseQuestion(input json.RawMessage) *koewire.Question {
	var in struct {
		Questions json.RawMessage `json:"questions"`
	}
	if json.Unmarshal(input, &in) != nil {
		return nil
	}
	return provider.ParseQuestions(in.Questions)
}

// diffData is the structuredPatch of an Edit or Write result, its path
// relative to the session's folder cwd when inside it (provider.RelPath).
func diffData(cwd, tool string, input, response json.RawMessage) *koewire.Diff {
	if tool != "Edit" && tool != "Write" {
		return nil
	}
	var resp struct {
		StructuredPatch []struct {
			OldStart int64    `json:"oldStart"`
			OldLines int64    `json:"oldLines"`
			NewStart int64    `json:"newStart"`
			NewLines int64    `json:"newLines"`
			Lines    []string `json:"lines"`
		} `json:"structuredPatch"`
	}
	if json.Unmarshal(response, &resp) != nil || len(resp.StructuredPatch) == 0 {
		return nil
	}
	path := "file"
	var in struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(input, &in) == nil && in.FilePath != "" {
		if p := provider.RelPath(cwd, in.FilePath); p != "" {
			path = p
		}
	}
	hunks := make([]koewire.DiffHunk, len(resp.StructuredPatch))
	for i, h := range resp.StructuredPatch {
		if h.Lines == nil {
			h.Lines = []string{}
		}
		hunks[i] = koewire.DiffHunk{OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines, Lines: h.Lines}
	}
	return &koewire.Diff{FilePath: path, IsNewFile: tool == "Write", Hunks: hunks}
}

// fileTools are the tools whose success changes a file named in their input.
var fileTools = map[string]bool{"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true}

// modifiedFiles is the files_modified of a file tool's success, its paths
// relative to the session's folder cwd.
func modifiedFiles(cwd, tool string, input json.RawMessage, diff *koewire.Diff) []koewire.FileChange {
	if !fileTools[tool] {
		return nil
	}
	var in struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}
	if json.Unmarshal(input, &in) != nil {
		return nil
	}
	path := in.FilePath
	if path == "" {
		path = in.NotebookPath
	}
	if path == "" {
		return nil
	}
	fc := koewire.FileChange{Path: provider.RelPath(cwd, path), Status: "modified"}
	if diff != nil {
		if diff.IsNewFile {
			fc.Status = "added"
		}
		for _, h := range diff.Hunks {
			for _, l := range h.Lines {
				switch {
				case strings.HasPrefix(l, "+"):
					fc.Additions++
				case strings.HasPrefix(l, "-"):
					fc.Deletions++
				}
			}
		}
	}
	return []koewire.FileChange{fc}
}
