// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && claude_real && !windows

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	model "koecode.ai/engine/internal/testutil/fakeclaude/scriptedmodel"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

func TestE2EClaudePlan(t *testing.T) {
	exe, err := exec.LookPath("claude")
	if err != nil {
		t.Skip(err)
	}
	script := workerScript(t, model.Bash, sm.Call{Name: "mcp__koecode__finish_step"})
	runWorkerPlan(t, "claude_code", "haiku", func(e *engine) {
		_, url := sm.New(t, sm.Messages, script)
		// Keep the interactive owner scripted. Only the print worker runs the CLI.
		wrapper := filepath.Join(e.home, "claude")
		sh := "#!/bin/sh\nfor arg do case $arg in -p|--print) exec " + shellQuote(exe) + " \"$@\";; esac; done\nexec " + shellQuote(filepath.Join(binDir, "claude")) + " \"$@\"\n"
		if err := os.WriteFile(wrapper, []byte(sh), 0700); err != nil {
			t.Fatal(err)
		}
		e.extraEnv = append(e.extraEnv, "KOECODE_E2E_CLAUDE="+wrapper)
		e.extraEnv = append(e.extraEnv, model.Env(strings.TrimSuffix(url, "/v1"), e.home)...)
		e.extraEnv = append(e.extraEnv, sm.NewOffline(t).Env()...)
	}, nil)
}
