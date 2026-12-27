// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"testing"

	"koecode.ai/engine/internal/provider"
)

func TestModelFits(t *testing.T) {
	cat := testCatalog()
	cases := []struct {
		agent, model string
		want         bool
	}{
		{"claude_code", "opus", true},
		{"claude_code", "gpt-5.1-codex", false},
		{"codex", "opus", false},
		{"codex", "gpt-5.1-codex", true},
		{"gemini", "opus", false},          // a Claude model never goes to another agent
		{"gemini", "gemini-2.5-pro", true}, // it lists none: its own names go
	}
	for _, c := range cases {
		if got := provider.ModelFits(cat[c.agent], c.model); got != c.want {
			t.Errorf("ModelFits(%s, %s) = %v", c.agent, c.model, got)
		}
	}
}
