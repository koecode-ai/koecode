// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Every cause of the common failure model holds its agent with one cause
// of the plan's hold, whatever agent gave it. The reset time is the
// agent's, untouched.
func TestExitWhyCauses(t *testing.T) {
	reset := time.Date(2026, 12, 18, 17, 0, 0, 0, time.UTC)
	reason := texts.PlanAgentFailure("x")
	for cause, want := range map[provider.ExternalCause]koewire.PlanHoldCause{
		provider.ExternalUsageLimit:  koewire.PlanHoldCauseUsageLimit,
		provider.ExternalCredentials: koewire.PlanHoldCauseCredentials,
		provider.ExternalService:     koewire.PlanHoldCauseService,
		provider.ExternalNetwork:     koewire.PlanHoldCauseNetwork,
	} {
		why := exitWhy(provider.PrintExit{External: true, Cause: cause, RetryAt: reset}, reason)
		if why.cause != want || !why.retryAt.Equal(reset) || why.reason.Text != reason.Text {
			t.Errorf("%s: held as %+v, want %s until %v", cause, why, want, reset)
		}
	}
}
