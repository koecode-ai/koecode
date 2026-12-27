// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider_test

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// One parser for Claude Code's and OpenCode's questions, with
// Claude Code's filtering: options without a label and questions without
// a text or options are dropped.
func TestParseQuestions(t *testing.T) {
	q := provider.ParseQuestions(json.RawMessage(`[
		{"question": "Color?", "header": "Color", "options": [{"label": "Red", "description": "warm"}, {"label": ""}, {"label": "Blue"}]},
		{"question": "Nothing?", "options": [{"label": ""}]},
		{"question": "", "options": [{"label": "X"}]},
		{"question": "Empty?", "options": []}
	]`))
	if q == nil || len(q.Questions) != 1 || len(q.Answers) != 0 {
		t.Fatalf("questions %+v", q)
	}
	it := q.Questions[0]
	if it.Question != "Color?" || it.Header == nil || *it.Header != "Color" || len(it.Options) != 2 ||
		it.Options[0].Label != "Red" || it.Options[0].Description == nil || *it.Options[0].Description != "warm" ||
		it.Options[1].Label != "Blue" || it.Options[1].Description != nil {
		t.Fatalf("question %+v", it)
	}
	for _, raw := range []string{`[]`, `[{"question": "A", "options": []}]`, `{}`, `nope`} {
		if q := provider.ParseQuestions(json.RawMessage(raw)); q != nil {
			t.Errorf("%s: %+v", raw, q)
		}
	}
}
