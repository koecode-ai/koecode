// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/mcp/catalog"
)

func TestDeliveryReminder(t *testing.T) {
	for role, want := range map[catalog.Role]string{"worker": "finish_step", "reviewer": "finish_step", "contract_writer": "finish_step"} {
		jobs := NewJobTable()
		if err := jobs.Add(AgentJob{ID: "j"}); err != nil {
			t.Fatal(err)
		}
		next := jobs.deliveryReminder("j", role)
		if !strings.Contains(next(), want) || next() != "" {
			t.Fatalf("%s: expected one reminder for %s", role, want)
		}
		reported := jobs.deliveryReminder("j", role)
		if err := jobs.Report("j", func(AgentJob) error {
			if reported() != "" {
				t.Fatal("reminder during report")
			}
			return nil
		}); err != nil || reported() != "" {
			t.Fatalf("after report: %v", err)
		}
	}
}

// The job table: alive between Add and Remove, one report taken at a time
// and once, counted only when it is accepted.
func TestJobTable(t *testing.T) {
	jobs := NewJobTable()
	if err := jobs.Add(AgentJob{ID: " AB-1 ", Role: AgentWorker}); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Add(AgentJob{ID: "ab-1"}); err != ErrJobExists {
		t.Errorf("twice: %v", err)
	}
	if err := jobs.Add(AgentJob{}); err == nil {
		t.Error("an empty id was added")
	}
	if j, ok := jobs.Job("Ab-1"); !ok || j.ID != "ab-1" || j.Role != AgentWorker {
		t.Errorf("job: %+v %v", j, ok)
	}
	inside := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error)
	go func() {
		done <- jobs.Report("ab-1", func(AgentJob) error { close(inside); <-release; return nil })
	}()
	<-inside
	if err := jobs.Report("ab-1", func(AgentJob) error { return nil }); err != ErrJobReported {
		t.Errorf("while reporting: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Errorf("report: %v", err)
	}
	if len(jobs.Live()) != 1 {
		t.Errorf("live: %v", jobs.Live())
	}
	if _, reported, ok := jobs.Remove("AB-1"); !ok || !reported {
		t.Errorf("remove: %v %v", reported, ok)
	}
	if _, ok := jobs.Job("ab-1"); ok {
		t.Error("alive after Remove")
	}
	if err := jobs.Report("ab-1", func(AgentJob) error { return nil }); err != ErrJobGone {
		t.Errorf("gone: %v", err)
	}
}
