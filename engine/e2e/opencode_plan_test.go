// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && opencode_real && !windows

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	oc "koecode.ai/engine/internal/testutil/fakeopencode/scriptedmodel"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

func TestE2EOpenCodePlan(t *testing.T) {
	if _, err := exec.LookPath("opencode"); err != nil {
		t.Skip(err)
	}
	script := workerScript(t, func(command string) sm.Call {
		return sm.Call{Name: "shell", Args: map[string]any{"command": command}}
	}, sm.Call{Name: "koecode_finish_step"})
	runWorkerPlan(t, "opencode", oc.FullID, func(e *engine) {
		_, url := sm.New(t, sm.ChatCompletions, script)
		cfg, err := json.Marshal(map[string]any{"provider": oc.ProviderConfig(url), "small_model": oc.FullID})
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(e.home, ".config", "opencode")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "opencode.json"), cfg, 0600); err != nil {
			t.Fatal(err)
		}
		e.extraEnv = append(e.extraEnv, "XDG_CONFIG_HOME="+filepath.Dir(dir))
		e.extraEnv = append(e.extraEnv, sm.NewOffline(t).Env()...)
	}, nil)
}
