// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider/agenttext"
)

// Co-authorship off (RunConfig.DisableCommitAttribution): the system prompt
// of the agent that does a step carries the «no AI attribution» rule; on,
// it does not.
func TestAgentCommitAttribution(t *testing.T) {
	for _, off := range []bool{true, false} {
		f := newBuildFixtureWith(t, plans.Settings{}, func(c *plans.RunConfig) {
			c.DisableCommitAttribution = func() bool { return off }
		})
		newRepo(t, f.root, "app")
		f.start(t, f.launchableSteps(t, "Disco", "app").Plan.ID)
		w := f.agent(t, 1)
		if got := strings.Contains(w.SystemPrompt, agenttext.CommitAttributionOptOut); got != off {
			t.Fatalf("co-authorship off=%v: the step's agent has the rule=%v", off, got)
		}
	}
}
