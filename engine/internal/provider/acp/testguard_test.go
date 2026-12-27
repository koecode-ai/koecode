// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/testguard"
)

// Every command of the catalogue's included agents is a CLI the tests may
// not run (testguard.Agents).
func TestIncludedCommandsAreGuarded(t *testing.T) {
	for _, e := range included {
		c := e.command
		if !slices.Contains(testguard.Agents, c) {
			t.Errorf("%s (%s) is not in testguard.Agents", c, e.id)
		}
	}
}
