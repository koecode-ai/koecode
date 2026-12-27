// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/turngate"
)

// countingRunner launches nothing and counts the launches.
type countingRunner struct {
	mu       sync.Mutex
	launched []string
}

func (r *countingRunner) Launch(job provider.PrintJob, _ func(provider.PrintExit)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.launched = append(r.launched, job.ID)
	return nil
}

func (r *countingRunner) Cancel(string) {}

func (r *countingRunner) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.launched)
}

// A plan agent's launch waits while the engine drains and goes on once the
// drain is abandoned; one held when its service stops launches nothing
// (errNotAdmitted).
func TestLaunchGoesThroughTheTurnGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := turngate.New()
		life, stop := context.WithCancel(t.Context())
		l := &agentLauncher{gate: gate, life: life}
		r := &countingRunner{}

		gate.Drain()
		done := make(chan error, 1)
		go func() { done <- l.launch(r, provider.PrintJob{ID: "a"}, func(provider.PrintExit) {}) }()
		synctest.Wait()
		if r.count() != 0 || gate.Held() != 1 {
			t.Fatalf("launched %d while draining, %d held", r.count(), gate.Held())
		}
		gate.Reopen()
		if err := <-done; err != nil || r.count() != 1 {
			t.Fatalf("after the drain: %v, %d launched", err, r.count())
		}
		if gate.Drain() {
			t.Fatal("a launched agent's admission still in flight")
		}

		go func() { done <- l.launch(r, provider.PrintJob{ID: "b"}, func(provider.PrintExit) {}) }()
		synctest.Wait()
		stop()
		if err := <-done; !errors.Is(err, errNotAdmitted) || r.count() != 1 {
			t.Fatalf("held launch after the stop: %v, %d launched", err, r.count())
		}
	})
}
