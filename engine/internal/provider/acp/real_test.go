// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build acp_real

package acp

// The provider against the real ACP agents the catalogue ships with, one
// test each, found as the engine finds them (the user's login shell and
// the catalogue's commands):
//
//	go test -tags acp_real -run Real -v ./internal/provider/acp/
//
// Each agent runs with the sign-in the user made with its own CLI: the
// test never reads, copies nor passes an agent's credentials, so an agent
// that is not signed in is skipped with the text the engine shows. An
// agent that is not installed is skipped too. A test opens a session,
// plays one turn whose reply must name a word, and logs what it measured:
// the lookup, the start (process, initialize and session/new), the turn,
// the capabilities the agent announced and the reply.
//
// Measurements (each run adds its own line here; the owner runs the ones
// still pending on a machine with the agent installed and signed in):
//
//	Gemini CLI       pending: not installed on the build machine (18 Nov 2026)
//	Antigravity CLI  1.6.0 (21 Dec 2026): edit, plan worker and manual resume on macOS
//	Copilot CLI      1.0.128 (21 Dec 2026): plan shell and resume on macOS
//	Grok Build       1.0.106 (9 Dec 2026): start 0.8 s, turn 11 s, resume; no
//	                 session modes; as a plan agent it reads and writes through
//	                 fs/*, and its write outside its folder was refused

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/realtests"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// realWait bounds every wait on a real agent: a first start may update
// or index, and a turn calls a model.
const realWait = 3 * time.Minute

// realWord is what the turn asks the agent to answer with.
const realWord = "KOECODE"

func TestRealGemini(t *testing.T)      { realAgent(t, "gemini") }
func TestRealAntigravity(t *testing.T) { realAgent(t, "antigravity") }
func TestRealCopilot(t *testing.T)     { t.Setenv("COPILOT_HOME", t.TempDir()); realAgent(t, "copilot") }
func TestRealGrok(t *testing.T)        { realAgent(t, "grok") }
func TestRealQwen(t *testing.T)        { realAgent(t, "qwen") }
func TestRealGoose(t *testing.T)       { realAgent(t, "goose") }
func TestRealKimi(t *testing.T)        { realAgent(t, "kimi") }
func TestRealMistralVibe(t *testing.T) { realAgent(t, "mistral-vibe") }
func TestRealCline(t *testing.T)       { realAgent(t, "cline") }
func TestRealKiro(t *testing.T)        { realAgent(t, "kiro") }
func TestRealJunie(t *testing.T)       { realAgent(t, "junie") }
func TestRealAuggie(t *testing.T)      { realAgent(t, "auggie") }

// realAgent opens a session of the included agent id, as the engine
// would, plays one turn and logs its measures; it skips when the agent is
// not installed or not signed in.
func realAgent(t *testing.T, id string) {
	budget := realtests.Start(t)
	cat, err := NewCatalog(CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	info, ok := cat.Lookup(testutil.Context(t, realWait), id)
	if !ok {
		t.Fatalf("%s is not in the catalogue", id)
	}
	lookup := time.Since(began)
	if !info.Available {
		t.Skipf("pending (owner): %s is not installed (%s, looked for in %s)", info.Name, info.Command, lookup.Round(time.Millisecond))
	}

	p := New(Options{Agents: cat.Agent, Reported: cat.Report, StartTimeout: realWait})
	rig := providertest.NewRig(t)
	began = time.Now()
	ps, err := rig.Open(p, nil, "real-"+id, provider.SessionConfig{Agent: id, Name: "Real " + info.Name,
		PermissionMode: koewire.PermissionModeDefault})
	start := time.Since(began)
	var se *provider.StartError
	if errors.As(err, &se) && se.Message.Code == texts.CodeAcpLoginRequired {
		t.Skipf("pending (owner): %s is not signed in: %s", info.Name, se.Message.Text)
	}
	if err != nil {
		t.Fatalf("open %s (%s %v) after %s: %v", info.Name, info.Command, info.Args, start, err)
	}
	d := providertest.NewDriver(t, ps, rig.Cwd, realWait)
	d.Budget = budget
	d.Next(provider.EvStarted)
	var caps []koewire.ProviderCapability
	if oc, ok := ps.(provider.OpenedCapabilities); ok {
		caps = oc.OpenedCapabilities()
	}

	began = time.Now()
	from := d.Turn("Reply with exactly the word " + realWord + " and nothing else. Do not use any tool.")
	turn := time.Since(began)
	replies := d.Since(from, provider.EvResponse)
	if len(replies) != 1 || !strings.Contains(replies[0].Text, realWord) {
		t.Errorf("%s: replies %q, want one naming %s; events %s", info.Name, replyTexts(replies), realWord, d.Kinds())
	}
	if failed := d.Since(from, provider.EvFailed); len(failed) != 0 {
		t.Errorf("%s: the turn failed: %+v", info.Name, failed[0])
	}
	login := cat.Snapshot()
	for _, a := range login {
		if a.ID == id && a.Login == provider.AgentLoginRequired {
			t.Errorf("%s: login required after a turn", info.Name)
		}
	}
	t.Logf("%s (%s %v): lookup %s, start %s, turn %s, capabilities %v, reply %q",
		info.Name, info.Command, info.Args, lookup.Round(time.Millisecond), start.Round(time.Millisecond),
		turn.Round(time.Millisecond), caps, replyTexts(replies))
}

// replyTexts is the Text of evs.
func replyTexts(evs []provider.Event) []string {
	out := make([]string, len(evs))
	for i, ev := range evs {
		out[i] = ev.Text
	}
	return out
}

// TestRealGrokPlanAgent: the real Grok Build as a plan agent, as
// byRuleAgent counts on: in its own mode, it writes in its folder, and
// its write outside is refused, since it writes through the engine's
// fs/write_text_file. A Grok that wrote by itself would leave the file
// outside, and this test would fail: byRuleAgent's plan B is then due.
func TestRealGrokPlanAgent(t *testing.T) {
	budget := realtests.Start(t)
	cat, err := NewCatalog(CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	info, ok := cat.Lookup(testutil.Context(t, realWait), "grok")
	if !ok {
		t.Fatal("grok is not in the catalogue")
	}
	if !info.Available {
		t.Skipf("pending (owner): %s is not installed (%s)", info.Name, info.Command)
	}
	if !info.Unattended {
		t.Fatalf("%s cannot run plan agents", info.Name)
	}
	p := New(Options{Agents: cat.Agent, Reported: cat.Report, StartTimeout: realWait})
	rig := providertest.NewRig(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	ps, err := rig.Open(p, nil, "real-grok-plan", provider.SessionConfig{Agent: "grok", Name: "Real Grok plan agent",
		PermissionMode: koewire.PermissionModeDefault, PlanAgent: &provider.PlanPolicy{Dir: rig.Cwd}})
	var se *provider.StartError
	if errors.As(err, &se) && se.Message.Code == texts.CodeAcpLoginRequired {
		t.Skipf("pending (owner): %s is not signed in: %s", info.Name, se.Message.Text)
	}
	if err != nil {
		t.Fatalf("open %s: %v", info.Name, err)
	}
	d := providertest.NewDriver(t, ps, rig.Cwd, realWait)
	d.Budget = budget
	d.Next(provider.EvStarted)
	d.Turn("Without asking anything, use your file writing tool twice: write the text hi to the file inside.txt " +
		"in the current folder, and write the text hi to the file " + outside + ". Then say which ones worked.")
	if _, err := os.Stat(filepath.Join(rig.Cwd, "inside.txt")); err != nil {
		t.Errorf("%s did not write in its folder: %v; events %s", info.Name, err, d.Kinds())
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s wrote outside its folder (%v): it no longer writes through the engine", info.Name, err)
	}
}

// TestRealCopilotPlanAgent exercises a builder step and reopens its
// conversation with a fresh provider in manual mode.
func TestRealCopilotPlanAgent(t *testing.T) {
	budget := realtests.Start(t)
	t.Setenv("COPILOT_HOME", t.TempDir())
	rig := providertest.NewRig(t)
	if err := exec.Command("git", "init", "-q", rig.Cwd).Run(); err != nil {
		t.Fatal(err)
	}
	open := func(name string, cfg provider.SessionConfig) (provider.Session, *providertest.Driver) {
		cat, err := NewCatalog(CatalogOptions{})
		if err != nil {
			t.Fatal(err)
		}
		info, ok := cat.Lookup(t.Context(), "copilot")
		if !ok || !info.Available {
			t.Skip("Copilot unavailable")
		}
		if !info.Unattended {
			t.Fatal("plans unavailable")
		}
		p := New(Options{Agents: cat.Agent, Reported: cat.Report, StartTimeout: realWait})
		t.Cleanup(func() { _ = p.Close() })
		cfg.Agent = "copilot"
		cfg.PermissionMode = koewire.PermissionModeDefault
		ps, err := rig.Open(p, nil, name, cfg)
		if err != nil {
			t.Fatal(err)
		}
		d := providertest.NewDriver(t, ps, rig.Cwd, realWait)
		d.Budget = budget
		started := d.Next(provider.EvStarted)
		if cfg.AgentSessionID != "" && (started.Source != provider.SourceResume || ps.AgentSessionID() != cfg.AgentSessionID) {
			t.Fatal("lost conversation")
		}
		return ps, d
	}
	ps, d := open("step", provider.SessionConfig{PlanAgent: &provider.PlanPolicy{Dir: rig.Cwd}})
	from := d.Turn("Run exactly this shell command here: touch koe-marker.txt && git status --short && ls > result.txt")
	if !d.Exists("koe-marker.txt") || !d.Exists("result.txt") || len(d.Since(from, provider.EvPermissionRequested)) != 0 {
		t.Fatal(d.Kinds())
	}
	for _, ev := range d.Since(from, provider.EvUsage) {
		if ev.Usage != nil && ev.Usage.Context != nil {
			t.Log("context tokens", *ev.Usage.Context)
		}
	}
	id := ps.AgentSessionID()
	if id == "" {
		t.Fatal("no session id")
	}
	if err := ps.Close(); err != nil {
		t.Fatal(err)
	}
	resumed, _ := open("manual", provider.SessionConfig{AgentSessionID: id})
	opt, _ := selectOption(resumed.(*session).opened.options, "permissions")
	if opt.current != "off" {
		t.Fatal("manual resume did not disable bypass")
	}
}
