// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"testing"

	"koecode.ai/engine/internal/testutil/launchrec"
)

// A project process is a line the user's shell runs: it keeps getting the
// same shell call, argv and environment (launchrec).
func TestLaunchGoldenProcess(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t, "KOECODE_PROCESS=inherited")
	h := newHarness(t, func(d *Deps) {
		d.Shell = r.Shell
		d.Env = nil // the engine's own environment
	})
	p := h.define(t, "Web", `'`+r.Exe+`' one "two words" "$KOECODE_PROCESS"`)
	h.start(t, p.ID)
	r.Check(t, "process", r.Result(t, true), map[string]string{h.root: "$ROOT"})
}
