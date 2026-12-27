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

// Requests that reach a session while its start is still opening the
// provider wait for the start: none of them may find the session half
// built (a nil provider session) or wait for a pump that never started.
func TestRequestsDuringStart(t *testing.T) {
	p := newStubProvider()
	p.openGate = make(chan struct{})
	m := newStubManager(t, p, nil)
	ctx := context.Background()

	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := rec.ID()
	resumed := make(chan error, 1)
	go func() { resumed <- m.Resume(ctx, id) }()
	<-p.opened

	sent := make(chan error, 1)
	go func() { sent <- m.SendPrompt(ctx, id, session.Prompt{Text: "hola"}) }()
	history := make(chan error, 1)
	go func() {
		_, err := m.ChatHistory(ctx, id, "", "", 0)
		history <- err
	}()
	closed := make(chan error, 1)
	go func() { closed <- m.Close(ctx, id) }()

	// A short wait shows the requests do not return before the start.
	shortCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := m.Cancel(shortCtx, id); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Cancel during start = %v", err)
	}

	close(p.openGate)
	within(t, 5*time.Second, "start, prompt, history and close", func() {
		if err := <-resumed; err != nil {
			t.Errorf("Resume: %v", err)
		}
		if err := <-sent; err != nil && !errors.Is(err, session.ErrNotRunning) {
			t.Errorf("SendPrompt: %v", err)
		}
		if err := <-history; err != nil {
			t.Errorf("History: %v", err)
		}
		if err := <-closed; err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if len(m.Running()) != 0 {
		t.Fatalf("still running: %v", m.Running())
	}
	if running(m, id) {
		t.Fatal("record still running")
	}
}

// A start that fails answers the requests that waited for it with
// ErrNotRunning, and Close does not block on what was never started.
func TestRequestsDuringFailedStart(t *testing.T) {
	p := newStubProvider()
	p.openGate = make(chan struct{})
	p.openErr = errors.New("no agent")
	m := newStubManager(t, p, nil)
	ctx := context.Background()

	rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	resumed := make(chan error, 1)
	go func() { resumed <- m.Resume(ctx, rec.ID()) }()
	<-p.opened
	sent := make(chan error, 1)
	go func() { sent <- m.SendPrompt(ctx, rec.ID(), session.Prompt{Text: "hola"}) }()
	closed := make(chan error, 1)
	go func() { closed <- m.Close(ctx, rec.ID()) }()
	time.Sleep(20 * time.Millisecond)
	close(p.openGate)

	within(t, 5*time.Second, "failed start", func() {
		if err := <-resumed; err == nil {
			t.Error("Resume did not fail")
		}
		if err := <-sent; err != nil && !errors.Is(err, session.ErrNotRunning) {
			t.Errorf("SendPrompt: %v", err)
		}
		if err := <-closed; err != nil && !errors.Is(err, session.ErrNotRunning) {
			t.Errorf("Close: %v", err)
		}
	})
}

// Close, Delete and Shutdown give up when their context ends before the
// session stopped, and Shutdown names the sessions still stopping.
func TestStopHonoursContext(t *testing.T) {
	p := newStubProvider()
	p.closeGate = make(chan struct{})
	m := newStubManager(t, p, nil)
	ctx := context.Background()

	a, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), Name: "b"})
	if err != nil {
		t.Fatal(err)
	}

	short := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(ctx, 100*time.Millisecond)
	}
	within(t, 2*time.Second, "Close", func() {
		c, cancel := short()
		defer cancel()
		if err := m.Close(c, a.ID()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Close = %v", err)
		}
	})
	within(t, 2*time.Second, "Delete", func() {
		c, cancel := short()
		defer cancel()
		if err := m.Delete(c, a.ID()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Delete = %v", err)
		}
	})
	if _, ok := m.Store().Session(a.ID()); !ok {
		t.Fatal("Delete removed a session that had not stopped")
	}
	within(t, 2*time.Second, "Shutdown", func() {
		c, cancel := short()
		defer cancel()
		err := m.Shutdown(c)
		var late *session.StopTimeoutError
		if !errors.As(err, &late) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Shutdown = %v", err)
		}
		want := []string{a.ID(), b.ID()}
		slices.Sort(want)
		if !slices.Equal(late.Sessions, want) {
			t.Errorf("sessions = %v, want %v", late.Sessions, want)
		}
	})

	// The stops went on in the background and end once released.
	close(p.closeGate)
	within(t, 5*time.Second, "background stops", func() {
		for len(m.Running()) > 0 {
			time.Sleep(10 * time.Millisecond)
		}
	})
}
