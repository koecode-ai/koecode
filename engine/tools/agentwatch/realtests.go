// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"strings"

	"koecode.ai/engine/internal/testutil/realtests"
)

// realTestsSection is the part of an issue, under heading, that says
// which real tests of agent are due (docs/agent-tests.md, «The real tests»): when the canary
// found recordings that differ, and when the registry's matrix changed for
// an agent with no recordings. The watch runs none of them: they run by
// hand, some on the account's quota. Empty when the agent has none.
func realTestsSection(heading, agent string) string {
	tests := realtests.Of(agent)
	if len(tests) == 0 {
		return ""
	}
	var b strings.Builder
	quota := 0
	for _, t := range tests {
		if t.Quota {
			quota += t.Prompts
		}
	}
	fmt.Fprintf(&b, "\n## %s\n\nRun them by hand on a machine with the agent installed, in this order, before taking the new version (those that spend quota need the agent signed in, and take at most %d prompts on its account). Each one stops before it goes over its budget of prompts. See `engine/docs/agent-tests.md`, «The real tests».\n\n", heading, quota)
	b.WriteString("| # | Test | Model | Prompts | What it sees |\n| --- | --- | --- | --- | --- |\n")
	for i, t := range tests {
		model := "scripted, no quota"
		switch {
		case t.Quota:
			model = "the account's, **quota**"
		case t.Prompts == 0:
			model = "none"
		}
		fmt.Fprintf(&b, "| %d | `%s` (`%s`) | %s | %d | %s |\n", i+1, t.Name, strings.TrimSuffix(strings.TrimPrefix(t.Package, "./"), "/"), model, t.Prompts, t.Sees)
	}
	b.WriteString("\nFrom `engine/`:\n\n```sh\n" + strings.Join(realtests.Command(tests), "\n") + "\n```\n")
	return b.String()
}
