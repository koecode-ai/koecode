// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The reasons a plan keeps are Texts of the catalog
// (../protocol/schema/koewire/texts.yaml, plan_*), which the clients translate. The engine
// recognises the cases it acts on by their code (texts.Code…), never by
// their words.

// agentFailure is the failure an agent's exit reported, in its own words
// (provider.PrintExit.Failure); fallback when it reported none.
func agentFailure(failure string, fallback koewire.Text) koewire.Text {
	if failure == "" {
		return fallback
	}
	return texts.PlanAgentFailure(said(failure))
}
