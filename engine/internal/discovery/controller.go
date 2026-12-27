// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package discovery advertises the direct listener during pairing.
package discovery

import (
	"context"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

type State = koewire.AnnouncementState

const (
	Off         = koewire.AnnouncementStateOff
	Starting    = koewire.AnnouncementStateStarting
	Announced   = koewire.AnnouncementStateAnnounced
	Denied      = koewire.AnnouncementStateDenied
	Conflict    = koewire.AnnouncementStateConflict
	Unavailable = koewire.AnnouncementStateUnavailable
)

// On failure State selects the catalog reason at the wire boundary.
type Status struct {
	State State
	Name  string // Actual instance name, only when announced.
}

// Announcement projects the confirmed instance or a localized failure.
func (s Status) Announcement() *koewire.Announcement {
	a := &koewire.Announcement{State: s.State}
	switch s.State {
	case Announced:
		a.Name = new(s.Name)
	case Denied:
		a.Reason = new(texts.AnnouncementDenied())
	case Conflict:
		a.Reason = new(texts.AnnouncementConflict())
	case Unavailable:
		a.Reason = new(texts.AnnouncementUnavailable())
	}
	return a
}

type Inputs struct {
	Enabled bool
	Port    int    // Bound TCP port, zero when not listening.
	Window  uint64 // Nonzero generation of a committed window, zero when closed.
	Name    string // Machine display name.
}

// Request contains the entire public record. TXT is a single key=value entry.
type Request struct {
	Name    string
	Port    uint16
	Service string
	TXT     string
}

// Each platform provides func newBackend() Backend for assembly.
type BackendFactory func() Backend

// waitForLAN is internal to registration. Expose Unavailable while waiting
// for a network invalidation, without polling or retrying policy failures.
const waitForLAN State = "wait_for_lan"

type Backend interface {
	// Run owns one registration. Call confirmed on establishment and rename.
	// Only the built-in responder needs to refresh interfaces on network changes.
	// On cancellation, drain pending confirmations and withdraw even a late
	// success before returning. Return Denied, Conflict or Unavailable on
	// failure, or waitForLAN when no usable link remains.
	// The return value after cancellation is ignored.
	Run(ctx context.Context, req Request, network <-chan struct{}, confirmed func(string)) State
}

type Controller struct {
	backend Backend
	changed chan struct{}

	mu         sync.Mutex
	closed     bool
	status     Status
	inputs     Inputs
	generation uint64
	cancel     context.CancelFunc
	network    chan struct{}
	done       chan struct{}
}

// New uses an offline backend when none was supplied.
func New(backend Backend) *Controller {
	if backend == nil {
		backend = unsupportedBackend{}
	}
	return &Controller{backend: backend, changed: make(chan struct{}, 1), status: Status{State: Off}}
}

// Changed coalesces invalidations. Read Status after receiving one.
func (c *Controller) Changed() <-chan struct{} { return c.changed }

func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

func (c *Controller) setLocked(s Status) {
	if c.status == s {
		return
	}
	c.status = s
	signal(c.changed)
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (c *Controller) NetworkChanged() {
	c.mu.Lock()
	defer c.mu.Unlock()
	signal(c.network)
}

// Reconcile never waits for the system. Repeated snapshots, including after
// a failure, leave the current attempt alone.
func (c *Controller) Reconcile(in Inputs) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.inputs == in {
		return
	}
	c.inputs = in
	c.cancelLocked()
	if !in.Enabled || in.Port < 1 || in.Port > 65535 || in.Window == 0 {
		c.setLocked(Status{State: Off})
		return
	}

	req := Request{Name: instanceName(in.Name), Port: uint16(in.Port), Service: "_koecode._tcp", TXT: "v=1"}
	c.setLocked(Status{State: Starting})
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.network = make(chan struct{}, 1)
	previous := c.done
	c.done = make(chan struct{})
	go c.run(ctx, c.generation, req, c.network, previous, c.done)
}

func (c *Controller) cancelLocked() {
	c.generation++
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
		c.network = nil
	}
}

func (c *Controller) run(ctx context.Context, generation uint64, req Request, network <-chan struct{}, previous, done chan struct{}) {
	defer close(done)
	// Never overlap registrations, even across a rapid close and reopen.
	if previous != nil {
		<-previous
	}
	if ctx.Err() != nil {
		return
	}
	report := func(status Status) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if generation == c.generation {
			c.setLocked(status)
		}
	}
	confirm := func(name string) { report(Status{State: Announced, Name: name}) }
	state := c.backend.Run(ctx, req, network, confirm)
	for state == waitForLAN {
		report(Status{State: Unavailable})
		select {
		case <-ctx.Done():
			return
		case <-network:
			report(Status{State: Starting})
			state = c.backend.Run(ctx, req, network, confirm)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if generation != c.generation {
		return
	}
	c.cancelLocked()
	if state != Conflict && state != Denied {
		state = Unavailable
	}
	c.setLocked(Status{State: state})
}

// Close permanently stops registration and waits for withdrawal.
// Call without holding engine locks.
func (c *Controller) Close() {
	c.mu.Lock()
	c.closed = true
	c.cancelLocked()
	c.setLocked(Status{State: Off})
	done := c.done
	c.mu.Unlock()
	if done != nil {
		<-done
	}
}

func instanceName(name string) string {
	name = strings.ToValidUTF8(name, "")
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if len(name) > 63 {
		end := 63
		for !utf8.RuneStart(name[end]) {
			end--
		}
		name = strings.TrimSpace(name[:end])
	}
	if name == "" {
		return "KoeCode"
	}
	return name
}
