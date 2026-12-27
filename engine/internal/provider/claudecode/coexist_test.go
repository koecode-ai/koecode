// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/testutil/realtests"
)

// TestHooksCoexistWithProject checks that the engine's hooks never displace
// a project's own, with the real CLI: a temporary project with its own
// hooks (in .claude/settings.json and settings.local.json) runs one prompt
// with the engine's --settings file. Both the project's
// hooks and the engine's must fire, and the project's files must not
// change. It runs only with KOECODE_REAL_CLAUDE=1, without -short and
// with claude installed; it makes one small model request.
func TestHooksCoexistWithProject(t *testing.T) {
	budget := realtests.Start(t)
	exe, err := exec.LookPath(DefaultExecutable)
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home")
	}

	project := t.TempDir()
	claudeDir := filepath.Join(project, ".claude")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(project, "project-hooks.log")
	projectSettings := fmt.Sprintf(`{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "echo SessionStart >> '%[1]s'"}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "echo UserPromptSubmit >> '%[1]s'"}]}]
  }
}
`, marker)
	// The app's own place for hooks: one of the project's hooks lives here.
	local := fmt.Sprintf(`{
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "echo Stop >> '%s'"}]}]}
}
`, marker)
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(claudeDir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("settings.json", projectSettings)
	write("settings.local.json", local)

	server := hooktest.StartServer(t)
	var rec hooktest.Recorder
	agentID := ids.UUID()
	route, err := server.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: agentID, Cwd: project, Sink: rec.Sink}))
	if err != nil {
		t.Fatal(err)
	}
	settings, err := WriteSettings(t.TempDir(), "S1", route.URL(), "", false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The CLI keeps the conversation under ~/.claude/projects; this
		// folder belongs to the temporary project only.
		folder := ProjectFolder(home, project)
		if strings.HasPrefix(folder, ProjectsRoot(home)+string(filepath.Separator)) {
			_ = os.RemoveAll(folder)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	budget.Prompt(t)
	cmd := exec.CommandContext(ctx, exe, "-p", "--session-id", agentID, "--settings", settings,
		"--model", "haiku", "Reply with the single word OK.")
	cmd.Dir = project
	cmd.Env = append(os.Environ(), "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("claude: %v\n%s", err, out)
	}

	// The CLI may still be posting SessionEnd when it exits.
	deadline := time.Now().Add(5 * time.Second)
	engine := func() string { return strings.Join(rec.Names(), " ") }
	for !strings.Contains(engine(), "Stop:") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	got := engine()
	for _, name := range []string{"SessionStart", "UserPromptSubmit", "Stop"} {
		if !strings.Contains(got, name+":"+agentID) {
			t.Errorf("engine hook %s did not fire; engine got: %s", name, got)
		}
	}
	projectLog, _ := os.ReadFile(marker)
	for _, name := range []string{"SessionStart", "UserPromptSubmit", "Stop"} {
		if !strings.Contains(string(projectLog), name) {
			t.Errorf("project hook %s did not fire; project log: %q", name, projectLog)
		}
	}
	for name, want := range map[string]string{"settings.json": projectSettings, "settings.local.json": local} {
		data, err := os.ReadFile(filepath.Join(claudeDir, name))
		if err != nil || string(data) != want {
			t.Errorf(".claude/%s changed: %q (%v)", name, data, err)
		}
	}
	t.Logf("claude %s: engine hooks %s; project hooks %q", strings.TrimSpace(string(out)), got, projectLog)
}
