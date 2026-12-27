// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"encoding/json"

	"koecode.ai/engine/internal/wire/koewire"
)

// QuestionTool is the tool name of a question to the user: Claude Code's
// AskUserQuestion, the name clients and the session layer know a question
// by, so it is answered with its options and not with allow / deny. Other
// providers' questions (OpenCode's `question` tool) go under it too.
const QuestionTool = "AskUserQuestion"

// ParseQuestions is a list of questions as Claude Code's AskUserQuestion
// and OpenCode's question tool give them (question, header, options with
// label and description): the questions with a text and at least one option
// with a label, nil when none is left.
func ParseQuestions(list json.RawMessage) *koewire.Question {
	var in []struct {
		Question string  `json:"question"`
		Header   *string `json:"header"`
		Options  []struct {
			Label       string  `json:"label"`
			Description *string `json:"description"`
		} `json:"options"`
	}
	if json.Unmarshal(list, &in) != nil {
		return nil
	}
	st := &koewire.Question{Questions: []koewire.QuestionItem{}, Answers: []int64{}}
	for _, q := range in {
		if q.Question == "" {
			continue
		}
		item := koewire.QuestionItem{Question: q.Question, Header: q.Header}
		for _, o := range q.Options {
			if o.Label != "" {
				item.Options = append(item.Options, koewire.QuestionOption{Label: o.Label, Description: o.Description})
			}
		}
		if len(item.Options) > 0 {
			st.Questions = append(st.Questions, item)
		}
	}
	if len(st.Questions) == 0 {
		return nil
	}
	return st
}

// EngineQuestions is what a Provider whose agent has no question tool of
// its own (Codex, ACP agents) implements: its sessions get the engine's
// `ask_user` tool (catalog.AskUserTool) on the koecode MCP server, and the
// engine holds the question (session.Manager.AskUser), not the agent.
type EngineQuestions interface {
	EngineQuestions() bool
}

// TerminalYes is what a Session implements when its agent's terminal
// allows a call of a KoeCode tool with more numbers than «1»: all of them,
// one digit each («12»: once, and always).
type TerminalYes interface {
	TerminalYesKeys() string
}
