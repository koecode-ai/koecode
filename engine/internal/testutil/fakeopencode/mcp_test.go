// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// The fake starts the local MCP servers of its config as children and
// reaps one that ends while it runs, as the real server does: the child
// is gone, not left a zombie.
func TestMCPChildIsReaped(t *testing.T) {
	base := t.TempDir()
	pidFile := filepath.Join(base, "mcp.pid")
	cfg, _ := json.Marshal(map[string]any{"mcp": map[string]any{"servers": map[string]any{"koecode": map[string]any{
		"type": "local", "command": []string{fakecli.Write(t, filepath.Join(base, "mcp"), fakecli.Spec{Pid: pidFile})},
	}}}})
	cmd := exec.Command(script.Build(t), "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Env = append(os.Environ(), "OPENCODE_PASSWORD="+password,
		"XDG_DATA_HOME="+filepath.Join(base, "data"), "OPENCODE_CONFIG_CONTENT="+string(cfg))
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatalf("no listening line: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	pid := 0
	for pid == 0 {
		if b, err := os.ReadFile(pidFile); err == nil && strings.HasSuffix(string(b), "\n") {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if time.Now().After(deadline) {
			t.Fatal("the MCP server did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for {
		// A zombie still answers signal 0; a reaped child does not.
		if !platform.ProcessExists(pid) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the MCP server %d ended but was not reaped", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !platform.ProcessExists(cmd.Process.Pid) {
		t.Fatal("the fake ended")
	}
}
