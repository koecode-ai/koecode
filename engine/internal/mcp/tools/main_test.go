// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"testing"

	"koecode.ai/engine/internal/testutil/testbin"
)

// TestMain serves the engine's commands, so the agents' settings that
// name them (claudecode.SettingsJSON's hooks) can be made here.
func TestMain(m *testing.M) { testbin.Main(m) }
