// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"bytes"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// A server that is off is left out without a word, the engine's server
// wins over a server of its name, a transport or a name the agent does not
// take is skipped, and the log names servers and transports only, never a
// secret.
func TestUsableMCPServers(t *testing.T) {
	const secret = "s3cr3t-token"
	servers := []SessionMCPServer{
		{Name: "local", Enabled: true, Transport: MCPStdio, Command: "srv", Env: map[string]string{"TOKEN": secret}},
		{Name: "remote", Enabled: true, Transport: MCPHTTP, URL: "https://x", Headers: map[string]string{"Authorization": "Bearer " + secret}},
		{Name: "events", Enabled: true, Transport: MCPSSE, URL: "https://y", Headers: map[string]string{"X-Key": secret}},
		{Name: KoeCodeMCPName, Enabled: true, Transport: MCPStdio, Command: "fake", Env: map[string]string{"K": secret}},
		{Name: "bad name", Enabled: true, Transport: MCPStdio, Command: "z"},
		{Name: "off", Transport: MCPStdio, Command: "off-srv", Env: map[string]string{"TOKEN": secret}},
	}
	var buf bytes.Buffer
	use, skipped := UsableMCPServers(servers, func(t string) bool { return t != MCPSSE }, slog.New(slog.NewTextHandler(&buf, nil)))
	if len(use) != 2 || use[0].Name != "local" || use[1].Name != "remote" {
		t.Fatalf("use %+v", use)
	}
	if len(skipped) != 2 || skipped[0].Name != "events" || skipped[1].Name != "bad name" {
		t.Fatalf("skipped %+v", skipped)
	}
	out := buf.String()
	if strings.Contains(out, secret) {
		t.Fatalf("secret in the log: %s", out)
	}
	if strings.Contains(out, "off") {
		t.Fatalf("a server that is off in the log: %s", out)
	}
	for _, want := range []string{"server=koecode", "server=events", "transport=sse"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in the log: %s", want, out)
		}
	}
}

// MCPSecrets masks the env and header values, of the servers that are off
// too, the longest first, and leaves short ones (flags) alone; nil without
// any.
func TestMCPSecrets(t *testing.T) {
	if MCPSecrets([]SessionMCPServer{{Name: "a", Env: map[string]string{"DEBUG": "1"}}}) != nil {
		t.Fatal("a flag counted as a secret")
	}
	r := MCPSecrets([]SessionMCPServer{
		{Name: "a", Env: map[string]string{"TOKEN": "abcdef123", "DEBUG": "true"}},
		{Name: "b", Enabled: true, Headers: map[string]string{"Authorization": "Bearer abcdef123xyz"}},
		{Name: "c", Origin: koewire.McpServerOriginProject, Env: map[string]string{"KEY": "repo-key-42"}},
	})
	got := Redact(r, `env TOKEN=abcdef123 DEBUG=true KEY=repo-key-42; Authorization: Bearer abcdef123xyz`)
	if want := `env TOKEN=[secret] DEBUG=true KEY=[secret]; Authorization: [secret]`; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	if Redact(nil, "x") != "x" {
		t.Fatal("nil replacer changed the text")
	}
}

// The agents that skip a server are the table's: Codex no SSE, no agent a
// name it cannot take nor an unknown transport. An ACP agent's HTTP and SSE
// depend on what it announces, so they are not counted against it.
func TestMCPAgentsSkipping(t *testing.T) {
	all := []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderOpencode, koewire.AgentProviderCodex, koewire.AgentProviderAcp}
	for _, c := range []struct {
		name, transport string
		want            []koewire.AgentProvider
	}{
		{"db", MCPStdio, nil},
		{"web", MCPHTTP, nil},
		{"feed", MCPSSE, []koewire.AgentProvider{koewire.AgentProviderCodex}},
		{"ws", "ws", all},
		{"bad name", MCPStdio, all},
	} {
		if got := MCPAgentsSkipping(c.name, c.transport, false); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s: %v; want %v", c.name, c.transport, got, c.want)
		}
	}
	// A server Claude Code reads itself it never skips, whatever its name.
	if got := MCPAgentsSkipping("bad name", MCPStdio, true); !reflect.DeepEqual(got, all[1:]) {
		t.Errorf("a name Claude Code reads itself: %v", got)
	}
	if TakesMCPTransport(MCPAgentCodex, MCPSSE) || !TakesMCPTransport(MCPAgentACP, MCPSSE) || !TakesMCPTransport(MCPAgentQwenTerminal, MCPSSE) {
		t.Error("the table changed")
	}
}
