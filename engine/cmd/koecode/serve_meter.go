// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"

	"koecode.ai/engine/internal/domain/subscription"
	"koecode.ai/engine/internal/wire/koewire"
)

// newMeter is the agents' subscription meter: its changes and warnings go
// to the clients, and a warning to the launched
// plans with jobs on that agent (a usage_warning run event), whose owner,
// Koe included, hears it.
func (e *engine) newMeter() *subscription.Meter {
	return subscription.New(subscription.Options{
		Publish: func(m koewire.Message) { enginePublisher(e.mgr)(m) },
		// The catalogue is made before the meter (openHost).
		Name: func(id string) string {
			if info, ok := e.agents.Lookup(context.Background(), id); ok {
				return info.Name
			}
			return ""
		},
		// The run service is made after the meter, before any agent runs.
		Warned: func(w koewire.SubscriptionWarning) { e.runs.SubscriptionWarned(w) },
		// A window's reset passed: the poller asks for the new period. It is
		// made right after the meter (openHost).
		Retired: func(id string) { e.usage.Retired(id) },
	})
}
