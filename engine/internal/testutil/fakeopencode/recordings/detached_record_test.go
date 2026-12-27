// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build opencode_record

package recordings

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestDetachedCommandEndsWithSession runs the real `opencode serve` through
// the provider, as the engine does, with the scripted model: the shell tool
// runs a long command (OpenCode spawns it detached, in a process group and
// session of its own), the session is stopped, and the command must be
// gone. It also checks the command's environment has no server
// credentials.
func TestDetachedCommandEndsWithSession(t *testing.T) {
	bin := openCodeBinary(t)
	root := t.TempDir()
	work := filepath.Join(root, "work")
	for _, d := range []string{"data", "config/opencode", "cache", "xdgstate", "state", "work"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_, modelURL := scriptedmodel.New(t, work)
	cfg, _ := json.Marshal(map[string]any{"provider": scriptedmodel.ProviderConfig(modelURL)})
	if err := os.WriteFile(filepath.Join(root, "config", "opencode", "opencode.json"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	h := host.New(host.Config{Grace: time.Second})
	owner := host.SessionOwner("S1")
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.CloseOwner(context.Background(), owner) })
	p := opencode.New(opencode.Options{Executable: bin, Shell: "/bin/sh", StartTimeout: 60 * time.Second, Env: []string{
		"XDG_DATA_HOME=" + filepath.Join(root, "data"), "XDG_CONFIG_HOME=" + filepath.Join(root, "config"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"), "XDG_STATE_HOME=" + filepath.Join(root, "xdgstate"),
	}})
	ctx := testutil.Context(t, 90*time.Second)
	ps, err := p.Open(ctx, provider.SessionConfig{SessionID: "S1", Cwd: work, StateDir: filepath.Join(root, "state"),
		Spawner: h.For(owner), Model: scriptedmodel.FullID, PermissionMode: koewire.PermissionModeBypassPermissions}, nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for range ps.Events() {
		}
	}()
	pidFile := filepath.Join(work, "cmd.pid")
	envFile := filepath.Join(work, "cmd.env")
	if err := ps.SendPrompt(ctx, provider.Prompt{Text: "[run env > " + envFile + "; echo $$ > " + pidFile + "; exec sleep 300]"}); err != nil {
		t.Fatal(err)
	}
	pid := testutil.ReadPid(t, pidFile, 60*time.Second)
	info, _ := platform.ProcessInfo(pid)
	t.Logf("command pid %d, pgid %d, sid %d", pid, info.PGID, info.SID)
	env, _ := os.ReadFile(envFile)
	for _, kv := range strings.Split(string(env), "\n") {
		if k, v, _ := strings.Cut(kv, "="); k == "OPENCODE_PASSWORD" || strings.HasPrefix(k, "OPENCODE_SERVER_") {
			t.Logf("command env: %s=%q", k, v)
			if v != "" {
				t.Errorf("the command sees %s", k)
			}
		}
	}
	if err := ps.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for platform.ProcessExists(pid) {
		if time.Now().After(deadline) {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
			t.Fatalf("the command (pid %d) survived the session's stop", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
