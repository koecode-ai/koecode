// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/testutil/hooktest"
)

func TestSettingsFile(t *testing.T) {
	state := t.TempDir()
	url := "http://127.0.0.1:4242/hook/abc"
	path, err := WriteSettings(state, "S1", url, "", false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(state, "claude-settings", "S1.json") {
		t.Fatalf("path = %s", path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no POSIX modes: a file takes its folder's access list.
	if fi.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("file mode = %v", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(path))
	if di.Mode().Perm() != 0o700 && runtime.GOOS != "windows" {
		t.Errorf("dir mode = %v", di.Mode().Perm())
	}
	hookCommand, err := selfcmd.HookCommand(url)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]tuihooks.HookMatcher `json:"hooks"`
	}
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	spec14 := []string{"SessionStart", "SessionEnd", "Stop", "StopFailure", "Notification", "PreToolUse",
		"PostToolUse", "PostToolUseFailure", "PermissionRequest", "UserPromptSubmit", "PreCompact",
		"PostCompact", "SubagentStart", "SubagentStop"}
	for _, name := range append(spec14, "PermissionDenied") {
		ms := settings.Hooks[name]
		if len(ms) != 1 || len(ms[0].Hooks) != 1 {
			t.Errorf("%s: %+v", name, ms)
			continue
		}
		h := ms[0].Hooks[0]
		switch name {
		case "SessionStart", "SessionEnd":
			if h.Type != "command" || h.Command != hookCommand || h.Timeout != 5 {
				t.Errorf("%s: %+v", name, h)
			}
		default:
			if h.Type != "http" || h.URL != url || h.Timeout != 5 {
				t.Errorf("%s: %+v", name, h)
			}
		}
		if (name == "Notification") != (ms[0].Matcher == ".*") {
			t.Errorf("%s matcher %q", name, ms[0].Matcher)
		}
	}
	if len(settings.Hooks) != len(HookEvents) {
		t.Errorf("%d events", len(settings.Hooks))
	}
	for _, bad := range []string{"", "../x", "a/b", ".hidden"} {
		if _, err := WriteSettings(state, bad, url, "", false, false, nil); err == nil {
			t.Errorf("session id %q accepted", bad)
		}
	}
	if err := RemoveSettings(state, "S1"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveSettings(state, "S1"); err != nil {
		t.Fatal(err)
	}
}

// TestCommandHookPostsStdin runs the SessionStart command hook of the
// settings file as the CLI would (`koecode hook`, this test binary): the
// payload on stdin reaches the server whole, and the hook prints nothing.
func TestCommandHookPostsStdin(t *testing.T) {
	s := hooktest.StartServer(t)
	var rec hooktest.Recorder
	route, _ := s.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Sink: rec.Sink}))
	path, err := WriteSettings(t.TempDir(), "S1", route.URL(), "", false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]tuihooks.HookMatcher `json:"hooks"`
	}
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(hooktest.Hook("SessionStart", "A1", "source", "startup", "model", "x'\"$(y)"))
	if out := runCommandLine(t, settings.Hooks["SessionStart"][0].Hooks[0].Command, payload); out != "" {
		t.Fatalf("the hook printed %q", out)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(rec.Names()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := rec.Names(); len(got) != 1 || got[0] != "SessionStart:A1" {
		t.Fatalf("events = %v", got)
	}
	if ev := rec.Events()[0]; ev.Model != `x'"$(y)` || !bytes.Equal(ev.Raw, payload) {
		t.Fatalf("payload = %s", ev.Raw)
	}
}

// settingsPermissions reads the permissions of a generated settings file.
func settingsPermissions(t *testing.T, orchestrator bool) (allow, ask []string) {
	t.Helper()
	state := t.TempDir()
	path, err := WriteSettings(state, "S1", "http://127.0.0.1:1/h", "", false, orchestrator, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Ask   []string `json:"ask"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got.Permissions.Allow, got.Permissions.Ask
}

// Koe's settings file lets it call the orchestrator's tools without asking,
// but none of the tools with effect beyond its conversation: those go to the
// classifier of its auto mode, which an allow or ask rule would skip, but for
// provider.KoeAskTools (the MCP server writes), which an ask rule asks of the
// user every time.
func TestOrchestratorSettings(t *testing.T) {
	allow, ask := settingsPermissions(t, true)
	if !slices.Equal(ask, provider.KoeAskTools) || len(ask) != 5 {
		t.Errorf("Koe's ask rules: %v, want %v", ask, provider.KoeAskTools)
	}
	if !slices.Equal(allow, provider.KoeCodeNoAskTools(true)) {
		t.Errorf("allow = %v, want %v", allow, provider.KoeCodeNoAskTools(true))
	}
	for _, tool := range provider.KoeCodeEffectTools {
		if slices.Contains(allow, tool) {
			t.Errorf("Koe runs %s without asking", tool)
		}
	}
	for _, tool := range provider.OrchestratorAllowedTools {
		if !slices.Contains(allow, tool) && !slices.Contains(provider.KoeCodeEffectTools, tool) {
			t.Errorf("%s missing", tool)
		}
	}
	plain, _ := SettingsJSON("http://127.0.0.1:1/h", "", false, false, nil, nil)
	// get_sessions_overview is read-only now, which every session runs.
	if bytes.Contains(plain, []byte("post_decision")) {
		t.Error("a standard session's settings allow the orchestrator's tools")
	}
	// Another session keeps the tools with effect it ran before.
	other, _ := settingsPermissions(t, false)
	for _, tool := range []string{"send_message", "create_session", "stop_session", "clear_session"} {
		if !slices.Contains(other, provider.KoeCodeToolPrefix+tool) {
			t.Errorf("a standard session is asked about %s", tool)
		}
	}
}

// No session but Koe has delete_session out of its ask rules (Koe leaves it
// to its auto mode): every other session's settings leave delete_session out
// of the allow list and always ask about it.
func TestStandardSessionAsksBeforeDeletingSessions(t *testing.T) {
	data, err := SettingsJSON("http://127.0.0.1:1/h", "", false, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Ask   []string `json:"ask"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	const del = "mcp__koecode__delete_session"
	if slices.Contains(got.Permissions.Allow, del) {
		t.Errorf("a standard session may delete sessions without asking: %v", got.Permissions.Allow)
	}
	if !slices.Equal(got.Permissions.Ask, []string{del}) {
		t.Errorf("ask = %v, want [%s]", got.Permissions.Ask, del)
	}
	if !slices.Equal(got.Permissions.Allow, provider.KoeCodeNoAskTools(false)) {
		t.Errorf("allow = %v, want %v", got.Permissions.Allow, provider.KoeCodeNoAskTools(false))
	}
	for _, tool := range provider.KoeCodeReadOnlyTools {
		if !slices.Contains(got.Permissions.Allow, tool) {
			t.Errorf("read-only %s asks: allow = %v", tool, got.Permissions.Allow)
		}
	}
}
