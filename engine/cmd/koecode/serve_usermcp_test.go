// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The user's MCP servers on a whole engine: a server of
// ~/.claude.json reaches a Codex session's thread/start (fakecodex, which
// logs every message it gets on stderr as Codex with RUST_LOG=debug does),
// and Claude Code's --mcp-config has only the engine's; the secrets of its
// env and headers are in no process's arguments and nowhere in the
// engine's logs (Codex's debug log of thread/start masked) or output.

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestServeUserMCPSecrets(t *testing.T) {
	const envSecret, headerSecret, koeSecret = "envsecret-4f9a1c", "hdrsecret-77b2e0", "koesecret-0d3e5a"
	home := t.TempDir()
	testutil.SetHome(t, home)
	t.Setenv("KC_TEST_HEADER_TOKEN", headerSecret)
	claudeJSON := `{"mcpServers":{
		"local-tool":{"type":"stdio","command":"/usr/bin/true","args":["--flag"],"env":{"TOOL_TOKEN":"` + envSecret + `"}},
		"remote-tool":{"type":"http","url":"https://mcp.example.test/mcp","headers":{"Authorization":"Bearer ${KC_TEST_HEADER_TOKEN}"}},
		"koecode":{"type":"stdio","command":"/usr/bin/true","env":{"KOE":"` + koeSecret + `"}}
	}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(claudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	opts, log := cxprovider.Options(t, "", cxscript.EnvMode+"="+cxscript.ModeDebugLog)
	// Codex's log (its stderr's lines), at debug level.
	var codexLog lockedBuffer
	opts.Logger = slog.New(slog.NewJSONHandler(&codexLog, &slog.HandlerOptions{Level: slog.LevelDebug}))
	r := startServeAt(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []provider.Provider{codex.New(opts)}...)
	c := r.dialKoeWire(t)
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)

	createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("codex")})
	createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("claude_code")})

	// Codex's thread/start has the user's servers, with their secrets
	// (over its stdin), and the engine's koecode, not the user's.
	reqs := cxscript.Requests(t, log, "thread/start")
	if len(reqs) == 0 {
		t.Fatal("no thread/start")
	}
	start := string(reqs[len(reqs)-1].Params)
	for _, want := range []string{`"local-tool"`, envSecret, `"remote-tool"`, "Bearer " + headerSecret, `"koecode"`} {
		if !strings.Contains(start, want) {
			t.Errorf("thread/start lacks %s: %s", want, start)
		}
	}
	if strings.Contains(start, koeSecret) {
		t.Errorf("the user's koecode server reached thread/start: %s", start)
	}

	// Claude Code's --mcp-config has only the engine's server: it reads
	// the user's itself.
	var claudeLog string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(r.fake.Log)
		if claudeLog = string(b); strings.Contains(claudeLog, " mcp-config ") {
			break
		}
	}
	mcpConfig := ""
	for _, line := range strings.Split(claudeLog, "\n") {
		if _, cfg, ok := strings.Cut(line, " mcp-config "); ok {
			mcpConfig = cfg
		}
	}
	if mcpConfig == "" {
		t.Fatalf("Claude Code got no --mcp-config:\n%s", claudeLog)
	}
	if b, err := os.ReadFile(mcpConfig); err == nil {
		mcpConfig = string(b)
	}
	if !strings.Contains(mcpConfig, `"koecode"`) || strings.Contains(mcpConfig, "local-tool") || strings.Contains(mcpConfig, "remote-tool") {
		t.Errorf("Claude Code's --mcp-config: %s", mcpConfig)
	}

	// No secret in the arguments of the processes, nor in the engine's
	// logs (Codex's debug log of thread/start masked) or output.
	argv, err := os.ReadFile(log + cxscript.ArgvSuffix)
	if err != nil {
		t.Fatal(err)
	}
	engineLog, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(codexLog.String(), "thread config") || !strings.Contains(codexLog.String(), "[secret]") {
		t.Fatalf("Codex's log has no masked line of its debug log:\n%s", codexLog.String())
	}
	places := map[string]string{
		"fakecodex's arguments":   string(argv),
		"Claude Code's arguments": claudeLog + mcpConfig,
		"Codex's log":             codexLog.String(),
		"the engine's log":        string(engineLog),
		"serve's output":          r.stderr.String(),
	}
	for where, text := range places {
		for _, secret := range []string{envSecret, headerSecret, koeSecret} {
			if strings.Contains(text, secret) {
				t.Errorf("%s has the secret %s:\n%s", where, secret, text)
			}
		}
	}
}
