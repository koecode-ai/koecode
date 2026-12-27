// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
)

// A Resume (or a Deliver, which starts the session) that comes between
// Delete's close and its removal of the record never leaves an agent
// running without a record: Delete either removes a session that stays
// stopped or refuses with ErrRunning, keeping the record.
func TestDeleteRacingAStart(t *testing.T) {
	p := newStubProvider()
	m := newStubManager(t, p, nil)
	ctx := context.Background()
	go func() { // every start says so; nobody waits for it here
		for range p.opened {
		}
	}()
	for i := range 30 {
		rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		id := rec.ID()
		stop := make(chan struct{})
		resumer := make(chan struct{})
		go func() {
			defer close(resumer)
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := m.Resume(ctx, id); errors.Is(err, session.ErrNotFound) {
					return
				}
			}
		}()
		delErr := m.Delete(ctx, id)
		close(stop)
		<-resumer
		_, saved := m.Store().Session(id)
		running := slices.Contains(m.Running(), id)
		switch {
		case delErr == nil && (saved || running):
			t.Fatalf("round %d: deleted, but saved %v, running %v", i, saved, running)
		case errors.Is(delErr, session.ErrRunning) && !saved:
			t.Fatalf("round %d: refused, but the record is gone", i)
		case delErr != nil && !errors.Is(delErr, session.ErrRunning):
			t.Fatalf("round %d: Delete: %v", i, delErr)
		}
		if delErr != nil {
			c, cancel := context.WithTimeout(ctx, 5*time.Second)
			if err := m.Delete(c, id); err != nil {
				t.Fatalf("round %d: second Delete: %v", i, err)
			}
			cancel()
		}
	}
}
