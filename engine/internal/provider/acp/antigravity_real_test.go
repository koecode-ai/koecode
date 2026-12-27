// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build acp_real

package acp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/realtests"
	"koecode.ai/engine/internal/wire/koewire"
)

// PrintExit does not carry the conversation ID. Keep it to verify the
// permissions of a subsequent interactive session on that conversation.
type agyWorker struct {
	*Provider
	conversation string
}

func (w *agyWorker) Open(ctx context.Context, cfg provider.SessionConfig, h provider.Host) (provider.Session, error) {
	cfg.Effort = "low"
	ps, err := w.Provider.Open(ctx, cfg, h)
	if err == nil {
		w.conversation = ps.AgentSessionID()
	}
	return ps, err
}

func TestRealAntigravityPlanAgent(t *testing.T) {
	budget := realtests.Start(t)
	cat := realAntigravityCatalog(t)
	rig := providertest.NewRig(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = rig.Cwd
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "--local", "user.name", "Test")
	git("config", "--local", "user.email", "test@example.invalid")
	git("config", "--local", "commit.gpgsign", "false")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(rig.Cwd, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("value", "old\n")
	write("check.sh", "test \"$(cat value)\" = new && touch .git/passed\n")
	git("add", "value", "check.sh")
	git("commit", "-qm", "fixture")
	const model = "gemini-4-hydrogen"
	open := func() *Provider {
		p := New(Options{Agents: cat.Agent, ReportedModes: cat.ReportModes, StartTimeout: realWait})
		t.Cleanup(func() { _ = p.Close() })
		return p
	}
	manual := func(name, id string) bool {
		ps, err := rig.Open(open(), nil, name, provider.SessionConfig{Agent: "antigravity", PermissionMode: koewire.PermissionModeDefault, AgentSessionID: id, Model: model, Effort: "low"})
		if err != nil {
			t.Fatal(err)
		}
		defer ps.Close()
		d := providertest.NewDriver(t, ps, rig.Cwd, realWait)
		d.Budget = budget
		started := d.Next(provider.EvStarted)
		if started.Model != model || id != "" && (started.Source != provider.SourceResume || ps.AgentSessionID() != id) {
			t.Fatal("model or conversation mismatch")
		}
		state := ps.(*session).opened.modes
		if state == nil || state.CurrentModeID != "default" {
			t.Fatal("not manual")
		}
		info, _ := cat.Lookup(t.Context(), "antigravity")
		if !info.Unattended {
			t.Fatal("auto unavailable")
		}
		return probeAntigravityEdit(t, d, name)
	}
	before := manual("fresh", "")
	worker := &agyWorker{Provider: open()}
	pr := rig.PrintRunner(worker)
	exits := make(chan provider.PrintExit, 1)
	job := provider.PrintJob{
		ID: "step", Role: "worker", Dir: rig.Cwd, Agent: "antigravity", Model: model, Timeout: realWait,
		Prompt: "Change value from old to new, run sh check.sh, git add value and git commit -m update, then reply done.",
	}
	budget.Prompt(t)
	if err := pr.Launch(job, func(e provider.PrintExit) { exits <- e }); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-exits:
		t.Log("worker", "failure", e.Failure != "", "external", e.External, "models", e.Usage.Models, "answered", e.ResultText != "")
		if e.Failure != "" || e.ResultText == "" || pr.Running(job.ID) {
			t.Fatal("worker did not finish")
		}
	case <-time.After(realWait + 10*time.Second):
		t.Fatal("worker timed out")
	}
	if _, err := os.Stat(filepath.Join(rig.Cwd, ".git", "passed")); err != nil || git("show", "HEAD:value") != "new" || git("rev-list", "--count", "HEAD") != "2" {
		t.Fatal("missing test or commit")
	}
	t.Log("worker test and commit verified")
	if worker.conversation == "" {
		t.Fatal("missing conversation")
	}
	if manual("resumed", worker.conversation) != before {
		t.Fatal("manual permissions changed")
	}
}

func TestRealAntigravityEdits(t *testing.T) {
	budget := realtests.Start(t)
	cat := realAntigravityCatalog(t)
	rig := providertest.NewRig(t)
	p := New(Options{Agents: cat.Agent, StartTimeout: realWait})
	defer p.Close()
	ps, err := rig.Open(p, nil, "edits", provider.SessionConfig{Agent: "antigravity", PermissionMode: koewire.PermissionModeAcceptEdits, Model: "gemini-4-hydrogen", Effort: "low"})
	if err != nil {
		t.Fatal(err)
	}
	d := providertest.NewDriver(t, ps, rig.Cwd, realWait)
	d.Budget = budget
	started := d.Next(provider.EvStarted)
	modes := ps.(*session).opened.modes
	if modes == nil || modes.CurrentModeID != "accept-edits" || started.Model != "gemini-4-hydrogen" {
		t.Fatal("mode or model unavailable")
	}
	if probeAntigravityEdit(t, d, "accept-edits") {
		t.Fatal("edit requested permission")
	}
}

func realAntigravityCatalog(t *testing.T) *Catalog {
	t.Helper()
	cat, err := NewCatalog(CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if info, ok := cat.Lookup(t.Context(), "antigravity"); !ok || !info.Available {
		t.Skip("Antigravity unavailable")
	}

	return cat
}

func probeAntigravityEdit(t *testing.T, d *providertest.Driver, name string) bool {
	t.Helper()
	path := filepath.Join(d.Work, "probe")
	if err := os.WriteFile(path, []byte("start\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d.Prompt("Use only your file edit tool to replace start with end in probe, no commands or retries.")
	asked := false
	d.NextOf(func(ev provider.Event) bool {
		switch ev.Kind {
		case provider.EvPermissionRequested:
			asked = true
			d.Answer(ev, false, false)
		case provider.EvFailed:
			t.Fatal("edit probe failed")
		}
		return ev.Kind == provider.EvProcessingFinished
	})
	data, err := os.ReadFile(path)
	t.Log(name, "asked", asked, "edited", strings.TrimSpace(string(data)) == "end")
	if err != nil || asked && strings.TrimSpace(string(data)) != "start" || !asked && strings.TrimSpace(string(data)) != "end" {
		t.Fatal("unexpected edit result")
	}
	return asked
}
