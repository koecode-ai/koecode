// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package termtest

import (
	"context"
	"sync"
	"time"
)

// FakePTY is an agent's terminal (provider.PTY) for the tests of what
// types into it: it records what is written and when, can play a tty in
// canonical mode, and shows what Show appends (Scrollback). It draws no
// input box: an agent's provider that reads one embeds it and draws its
// own.
type FakePTY struct {
	// CanonicalTTY: the tty is canonical (SetCanonical changes it). Mode,
	// when set, is the line mode instead, driven by the test: whether the
	// tty is canonical at the reads-th read of its mode (Canonical), once
	// writes writes reached it; no clock changes it.
	CanonicalTTY bool
	Mode         func(reads, writes int) bool

	mu     sync.Mutex
	writes []string
	times  []time.Time
	// canonicalWrites counts writes that happened in canonical mode.
	canonicalWrites int
	reads           int
	screen          []byte
	done            chan struct{}
}

// Scrollback is what the terminal shows.
func (p *FakePTY) Scrollback() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.screen...)
}

// Show appends s to what the terminal shows.
func (p *FakePTY) Show(s string) {
	p.mu.Lock()
	p.screen = append(p.screen, s...)
	p.mu.Unlock()
}

// Done is closed once the terminal ended (End).
func (p *FakePTY) Done() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.doneLocked()
}

// End ends the terminal.
func (p *FakePTY) End() {
	p.mu.Lock()
	defer p.mu.Unlock()
	close(p.doneLocked())
}

func (p *FakePTY) doneLocked() chan struct{} {
	if p.done == nil {
		p.done = make(chan struct{})
	}
	return p.done
}

func (p *FakePTY) Write(b []byte) error { return p.WriteWait(context.Background(), b) }

// WriteWait records b, and whether the tty was canonical then.
func (p *FakePTY) WriteWait(_ context.Context, b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.canonicalNow() {
		p.canonicalWrites++
	}
	p.writes = append(p.writes, string(b))
	p.times = append(p.times, time.Now())
	return nil
}

// Canonical reads the tty's line mode.
func (p *FakePTY) Canonical() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Mode != nil {
		p.reads++
	}
	return p.canonicalNow()
}

// canonicalNow is the tty's line mode now, without reading it. mu is held.
func (p *FakePTY) canonicalNow() bool {
	if p.Mode != nil {
		return p.Mode(p.reads, len(p.writes))
	}
	return p.CanonicalTTY
}

// SetCanonical makes the tty canonical, or raw.
func (p *FakePTY) SetCanonical(v bool) {
	p.mu.Lock()
	p.CanonicalTTY = v
	p.mu.Unlock()
}

// SetMode drives the tty's line mode from now on (Mode).
func (p *FakePTY) SetMode(mode func(reads, writes int) bool) {
	p.mu.Lock()
	p.Mode = mode
	p.mu.Unlock()
}

// Typed is what was written, each write's time, and how many writes
// found the tty canonical.
func (p *FakePTY) Typed() ([]string, []time.Time, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.writes...), append([]time.Time(nil), p.times...), p.canonicalWrites
}
