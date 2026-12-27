// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// behindLimit is the subscription limit of a watch a test makes fall
// behind.
const behindLimit = 16

// behindWatch makes the bus watch named name fall behind when the test
// asks (serveHooks.watch).
type behindWatch struct {
	name    string
	armed   atomic.Bool
	held    chan struct{}
	release chan struct{}
}

func newBehindWatch(name string) *behindWatch {
	return &behindWatch{name: name, held: make(chan struct{}), release: make(chan struct{})}
}

func (b *behindWatch) hook(name string, opts *session.SubscribeOptions, onEvent func(session.Event)) func(session.Event) {
	if name != b.name {
		return onEvent
	}
	opts.Limit = behindLimit
	return func(ev session.Event) {
		if b.armed.CompareAndSwap(true, false) {
			close(b.held)
			<-b.release
		}
		onEvent(ev)
	}
}

// fallBehind stops the watch at its next event, runs meanwhile, publishes
// more than the watch's limit so it is cut off for being slow, and lets it
// read again: what meanwhile did reaches it only through its resync.
func (b *behindWatch) fallBehind(t *testing.T, r *serveRun, meanwhile func()) {
	t.Helper()
	notice := func() {
		r.engine.mgr.Publish(session.Event{Topic: session.Topic{Kind: session.TopicEngine}, Time: time.Now(),
			Frame: &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed("x")}})
	}
	b.armed.Store(true)
	notice()
	select {
	case <-b.held:
	case <-time.After(10 * time.Second):
		t.Fatalf("the watch %s did not take its next event", b.name)
	}
	meanwhile()
	for range 2 * behindLimit {
		notice()
	}
	close(b.release)
}

// A plan's owner deleted while «plan-owners» was behind: the removal is
// lost with the cut subscription, and the resync hands the plan to Koe as
// a live removal does.
func TestServePlanOwnerGoneWhileBehind(t *testing.T) {
	w := newBehindWatch("plan-owners")
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.watch = w.hook })
	root := r.cwd
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := r.engine.mgr.Create(context.Background(), session.CreateRequest{Name: "Dueña", Cwd: root, ProjectID: proj.ID, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	ownerID := owner.Session.ID
	rec, err := r.engine.planSvc.Store().Create(proj.ID, func(rec *plans.Record) error {
		rec.Plan.Title = "Motor"
		rec.Plan.Status = koewire.PlanStatusPaused
		rec.Plan.Run = &koewire.PlanRunInfo{Branch: "plan/1-motor", Worktrees: []koewire.PlanWorktree{}, StartedBy: &ownerID}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	planID := rec.Plan.ID
	startedBy := func() *string {
		got, err := r.engine.planSvc.Store().Get(planID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Plan.Run.StartedBy
	}
	if by := startedBy(); by == nil || *by != ownerID {
		t.Fatalf("plan owned by %v, want %s", by, ownerID)
	}

	w.fallBehind(t, r, func() {
		if err := r.engine.mgr.Delete(context.Background(), ownerID); err != nil {
			t.Fatal(err)
		}
	})
	testutil.Eventually(t, "the plan handed to Koe after the resync", 10*time.Second, func() bool { return startedBy() == nil })
}
