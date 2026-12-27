// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// inPlaceRestarts is Claude Code's in-place restart rule: after a SessionEnd,
// /clear (also plan mode's «continue with clear») and compaction start a new
// conversation in the same process, and so does an in-process /resume, whose
// SessionEnd says resume. A SessionEnd of /clear or of an in-process /resume
// ends the conversation for such a restart.
var inPlaceRestarts = tuihooks.Restarts{
	Ends: []string{provider.SourceClear, provider.SourceResume},
	Starts: map[string]string{
		provider.SourceClear:   "",
		provider.SourceCompact: "",
		provider.SourceResume:  provider.SourceResume,
	},
}

// hookAnswers is how Claude Code's hooks read for the engine's answers:
// the prompt the engine typed comes back unwrapped of any
// <pasted_content>, compared without the line breaks beside it (pastedAs),
// and AskUserQuestion's PostToolUse carries its answers.
var hookAnswers = tuihooks.Answers{PromptText: UnwrapPasted, PromptTyped: pastedAs, QuestionTool: provider.QuestionTool, QuestionAnswers: questionAnswers}

// questionAnswers are the answers of AskUserQuestion's tool_response
// (question → the chosen option's label), nil when it has none.
func questionAnswers(raw json.RawMessage) map[string]string {
	var resp struct {
		Answers map[string]any `json:"answers"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &resp) != nil || resp.Answers == nil {
		return nil
	}
	out := make(map[string]string, len(resp.Answers))
	for q, v := range resp.Answers {
		if s, ok := v.(string); ok {
			out[q] = s
		}
	}
	return out
}
