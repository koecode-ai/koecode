// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// Removing a plan's workspace at the engine's start, when it finds the plan
// already integrated, takes the same mark integrating takes: while it runs,
// the plan counts as being integrated, so archiving or deleting it is refused
// instead of launching a second removal of the same workspace beside it.
func TestStartupRemovalTakesTheIntegratingMark(t *testing.T) {
	f := newStepFixture(t)
	rec, _ := f.reviewedCopies(t)
	planID := rec.Plan.ID
	// The plan branch is already in the user's branch: the engine integrates
	// it at its start and removes its workspace.
	gitT(t, f.root, "merge", "-q", "--ff-only", rec.Plan.Run.Branch)

	// A SessionIn that blocks the first copy of the removal, so the startup
	// integration is caught holding the mark.
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	block := func(string) bool {
		once.Do(func() { close(entered); <-release })
		return false
	}

	f.stopEngine(t)
	f.reopen(t)
	svc, err := plans.NewService(plans.ServiceDeps{Store: f.s, Projects: fakeProjects{projA: {ID: projA, Name: "Alpha", RootDirectory: &f.root}}})
	if err != nil {
		t.Fatal(err)
	}
	settings := f.runs.Settings()
	f.svc = svc
	cfg := plans.RunConfig{
		Service:  f.svc,
		Settings: settings,
		Runner:   &fakeRunner{exits: map[string]func(provider.PrintExit){}},
		Jobs:     plans.NewJobTable(),
		MCP:      &provider.MCPServer{Command: "koecode", Args: []string{"mcp"}},
		Now:      func() time.Time { return f.clock() },
	}
	if f.more != nil {
		f.more(&cfg)
	}
	cfg.SessionIn = block
	f.runs, err = plans.NewRunService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.runs.ResumeAfterStart()

	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the startup removal never began")
	}
	if !f.runs.Integrating(planID) {
		t.Error("the plan is not marked integrating while its workspace is removed at the start")
	}
	if _, err := f.svc.Archive(f.user, planID); err == nil || !strings.Contains(err.Error(), "is being integrated") {
		t.Errorf("archiving during the startup removal was not refused: %v", err)
	}
	close(release)
	f.runs.Wait()
	if st := f.get(t, planID).Plan.Status; st != koewire.PlanStatusMerged {
		t.Fatalf("plan %s after the startup integration", st)
	}
}
