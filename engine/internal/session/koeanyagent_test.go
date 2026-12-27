// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// koeMemoryMarker is the text Koe's memory carries in these tests.
const koeMemoryMarker = "MARKER-7f3c: the user prefers short answers"

// claudeCodeOnly are the names of Claude Code's own tools and mechanisms
// Koe's prompt may give only on Claude Code.
var claudeCodeOnly = []string{"ListAgents", "SendMessage", "notify_when_idle", "claude_code_address", "Claude Code's auto", "--permission-mode"}

// koeAgentKind is one kind of agent Koe may run on, as the catalogue
// describes it.
type koeAgentKind struct {
	id   string
	kind koewire.AgentProvider
	// instructions is its instruction file; "" is AGENTS.md.
	instructions string
}

// koeAgentKinds are Claude Code, Codex, OpenCode and a fake ACP agent,
// each with the instruction file its catalogue entry gives.
var koeAgentKinds = []koeAgentKind{
	{id: "claude_code", kind: koewire.AgentProviderClaudeCode, instructions: "CLAUDE.md"},
	{id: "codex", kind: koewire.AgentProviderCodex, instructions: "AGENTS.md"},
	{id: "opencode", kind: koewire.AgentProviderOpencode, instructions: "AGENTS.md"},
	{id: "fakeacp", kind: koewire.AgentProviderAcp},
}

// koeOn starts a new Koe on agent k, in a folder whose CLAUDE.md carries
// koeMemoryMarker. Every agent of the catalogue fits Koe here: what is
// tested is how Koe opens on each kind, not which kinds fit.
func koeOn(t *testing.T, k koeAgentKind) (*launchEngine, session.Record, provider.SessionConfig) {
	t.Helper()
	cat := koeCatalog().withEntry(k.id, func(a *provider.AgentInfo) {
		a.AutoKind = provider.AutoClassifier
		a.InstructionFile = k.instructions
	})
	if k.id == "fakeacp" {
		cat = append(cat, provider.AgentInfo{ID: "fakeacp", Name: "Fake ACP", Kind: koewire.AgentProviderAcp, Available: true, MCP: true,
			Capabilities: []koewire.ProviderCapability{koewire.ProviderCapabilityResume}, AutoKind: provider.AutoClassifier})
	}
	cat = cat.withEntry("claude_code", func(a *provider.AgentInfo) { a.InstructionFile = "CLAUDE.md" })
	home := t.TempDir()
	e := newLaunchEngine(t, cat, func(c *session.Config) {
		c.Home = home
		c.KoeAgentSetting = &memKoeAgent{id: k.id}
		c.KoeCodeMCP = &provider.MCPServer{Command: "/bin/koecode", Args: []string{"mcp"}}
	})

	dir := filepath.Join(t.TempDir(), "Koe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	memory := "# Koe's memory\n\n" + koeMemoryMarker + "\n"
	if err := os.WriteFile(filepath.Join(dir, session.KoeMemoryFile), []byte(memory), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, created, err := e.m.EnsureKoe(context.Background(), dir)
	if err != nil || !created {
		t.Fatalf("%s: EnsureKoe: %v, created %v", k.id, err, created)
	}
	if got := koeKind(t, e.m); got != k.kind {
		t.Fatalf("Koe runs %s, want %s", got, k.kind)
	}
	return e, rec, e.opened(t, k.kind, rec.ID())
}

// TestKoeOpensAlikeOnAnyAgent: on every kind of agent Koe opens with its
// prompt block, the `koecode` MCP server as orchestrator, the
// orchestrator's KoeCode tools without asking and its agent's auto mode;
// its memory reaches it exactly once (loaded by the agent when its
// instruction file is CLAUDE.md, else in the prompt, with the agent's
// fallback off) and the prompt names its path; the prompt names no tool of
// Claude Code elsewhere; the engine writes no other memory file.
func TestKoeOpensAlikeOnAnyAgent(t *testing.T) {
	for _, k := range koeAgentKinds {
		t.Run(k.id, func(t *testing.T) {
			_, rec, cfg := koeOn(t, k)
			prompt := strings.Join(cfg.PromptBlocks, "\n\n")
			memory := filepath.Join(cfg.Cwd, session.KoeMemoryFile)
			native := k.instructions == session.KoeMemoryFile

			// The prompt block, the MCP server, the tools, the mode.
			if !strings.Contains(prompt, "## Your role: Koe, the lead manager") {
				t.Error("no Koe block")
			}
			if !cfg.Orchestrator || cfg.KoeCodeMCP == nil || cfg.KoeCodeMCP.Env[catalog.RoleEnv] != string(catalog.RoleOrchestrator) {
				t.Errorf("orchestrator %v, koecode mcp %+v", cfg.Orchestrator, cfg.KoeCodeMCP)
			}
			for _, tool := range []string{"get_sessions_overview", "post_decision", "list_recipients", "pause_koe"} {
				if !provider.KoeCodeToolAllowed(provider.KoeCodeToolPrefix+tool, cfg.Orchestrator) {
					t.Errorf("%s asks", tool)
				}
			}
			if cfg.PermissionMode != session.KoePermissionMode || rec.PermissionMode != session.KoePermissionMode {
				t.Errorf("mode %q, saved %q: want its agent's auto mode", cfg.PermissionMode, rec.PermissionMode)
			}

			// No foreign names; how Koe sends.
			if !strings.Contains(prompt, "send_message") {
				t.Error("the prompt does not say how Koe sends")
			}
			for _, name := range claudeCodeOnly {
				if k.kind != koewire.AgentProviderClaudeCode && strings.Contains(prompt, name) {
					t.Errorf("the prompt names %q", name)
				}
			}
			if strings.Contains(prompt, "{{") {
				t.Error("a slot left in the prompt")
			}

			// The memory once, its path named.
			loaded := strings.Count(prompt, koeMemoryMarker)
			if native {
				loaded++ // the agent loads its CLAUDE.md itself
				if cfg.InjectedMemory != "" {
					t.Errorf("injected %q on an agent that loads it", cfg.InjectedMemory)
				}
			} else if cfg.InjectedMemory != memory {
				t.Errorf("injected memory = %q, want %q (the agent's fallback stays on)", cfg.InjectedMemory, memory)
			}
			if loaded != 1 {
				t.Errorf("the memory reaches Koe %d times", loaded)
			}
			if !strings.Contains(prompt, "Its CLAUDE.md ("+memory+") is your long-term memory") {
				t.Error("the prompt does not name the memory's path")
			}
			entries, err := os.ReadDir(cfg.Cwd)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != session.KoeMemoryFile {
				var names []string
				for _, en := range entries {
					names = append(names, en.Name())
				}
				t.Errorf("Koe's folder holds %q, want only its CLAUDE.md", names)
			}
		})
	}
}

// TestKoePromptPerAgent: the text is the same for every agent and names
// no agent's own tools; only the memory's wording follows who loads it.
func TestKoePromptPerAgent(t *testing.T) {
	cc := session.KoePrompt(session.KoePromptFor{Agent: koewire.AgentProviderClaudeCode, Memory: "/k/CLAUDE.md"})
	if strings.Contains(cc, "notify_when_idle") || !strings.Contains(cc, "is loaded automatically in every conversation") {
		t.Errorf("Claude Code's prompt:\n%s", cc)
	}
	other := session.KoePrompt(session.KoePromptFor{Agent: koewire.AgentProviderCodex, Memory: "/k/CLAUDE.md", MemoryInjected: true})
	if strings.Contains(other, "loaded automatically") || !strings.Contains(other, "KoeCode gives you its content") {
		t.Errorf("Codex's prompt:\n%s", other)
	}
	if session.KoePrompt(session.KoePromptFor{Agent: koewire.AgentProviderCodex, Memory: "/k/CLAUDE.md"}) != cc {
		t.Error("the prompt depends on the agent beyond its memory")
	}
	if session.KoeMemoryPrompt("/k/CLAUDE.md", " \n") != "" {
		t.Error("an empty memory makes a block")
	}
}

// TestKoeInternalMessagesOnAnyAgent: on an agent that is not Claude
// Code, a wake, an inbox answer (TellKoe's delivery), a plan's notice and
// another session's message reach an idle Koe as the engine's messages: each
// a background turn through the agent's API with the text as written, shown
// as a peer item, never a user turn nor typed.
func TestKoeInternalMessagesOnAnyAgent(t *testing.T) {
	for _, k := range koeAgentKinds[1:] {
		t.Run(k.id, func(t *testing.T) {
			e, rec, _ := koeOn(t, k)
			ctx := context.Background()
			stub := e.stubs[k.kind].session(rec.ID())
			stub.emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
			idle := func(what string) {
				testutil.Eventually(t, what, 10*time.Second, func() bool {
					st, err := state(e.m, rec.ID())
					return err == nil && st.Status == koewire.SessionStatusRunning && !busy(&st)
				})
			}
			idle("Koe ready")
			deliveries := []session.Delivery{
				{Text: provenance.AppMessagePrefix + "Digest: API ended a turn.", Origin: provenance.Digest()},
				{Text: provenance.AppMessagePrefix + "The user answered «Deploy?»: no.", Origin: provenance.Digest()},
				{Text: provenance.AppMessagePrefix + "Plan «Shop» is blocked.", Origin: provenance.Plan("p1")},
				{Text: "Is the schema ready?", Origin: provenance.Session("s-api", "API")},
			}
			for _, d := range deliveries {
				notNow, err := e.m.DeliverMessage(ctx, rec.ID(), d)
				if err != nil || notNow != "" {
					t.Fatalf("deliver %q = %q, %v", d.Text, notNow, err)
				}
				if st, _ := e.m.Session(rec.ID()); st.TurnOrigin == nil || *st.TurnOrigin != koewire.TurnOriginBackground {
					t.Fatalf("turn origin = %v", st.TurnOrigin)
				}
				stub.emit(provider.Event{Kind: provider.EvProcessingStarted})
				stub.emit(provider.Event{Kind: provider.EvProcessingFinished})
				idle("end of turn")
			}
			stub.mu.Lock()
			prompts := append([]string(nil), stub.prompts...)
			box := stub.box
			stub.mu.Unlock()
			if len(prompts) != len(deliveries) {
				t.Fatalf("prompts %q", prompts)
			}
			for i, d := range deliveries {
				// No session mark; another session's message goes inside
				// the data mark.
				want := d.Text
				if d.Origin.Kind == provenance.KindSession {
					want = provenance.Data(provenance.SessionSource(d.Origin.SenderName), d.Text)
				}
				if prompts[i] != want {
					t.Errorf("prompt %d = %q, want %q", i, prompts[i], want)
				}
			}
			if box != nil {
				t.Errorf("something typed in the input box: %q", *box)
			}
			testutil.Eventually(t, "the peer items", 5*time.Second, func() bool {
				page, err := e.m.ChatHistory(ctx, rec.ID(), "", "", 50)
				if err != nil {
					return false
				}
				peers := map[koewire.ChatPeerKind]int{}
				for _, it := range page.Items {
					if it.Kind == koewire.ChatItemKindUser {
						t.Fatalf("a user item: %+v", it)
					}
					if it.Peer != nil {
						peers[it.Peer.PeerKind]++
					}
				}
				return peers[koewire.ChatPeerKindApp] == 3 && peers[koewire.ChatPeerKindSession] == 1
			})
		})
	}
}

// TestKoeMemoryReadAgain: what Koe writes in its memory while it runs is in
// the blocks a new conversation of the same process takes, on an agent the
// engine gives the memory to.
func TestKoeMemoryReadAgain(t *testing.T) {
	_, _, cfg := koeOn(t, koeAgentKinds[1])
	const written = "MARKER-91bd: the user prefers Spanish commits"
	if err := os.WriteFile(cfg.InjectedMemory, []byte(written), 0o644); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(cfg.CurrentPromptBlocks(), "\n\n")
	if !strings.Contains(got, written) || strings.Contains(got, koeMemoryMarker) {
		t.Errorf("the memory a new conversation gets is not the one written:\n%s", got)
	}
}
