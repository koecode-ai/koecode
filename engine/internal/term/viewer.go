// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"errors"
	"io"
	"sync"
)

// DefaultViewerQueue is how much output may wait for a viewer before it is
// considered slow and its output is dropped until it catches up.
const DefaultViewerQueue = 1 << 20

// maxCoalesce bounds how much output one queued event gathers.
const maxCoalesce = 64 << 10

// EventKind says what a viewer Event carries.
type EventKind int

const (
	// EventOutput carries PTY output in Data.
	EventOutput EventKind = iota + 1
	// EventDropped says the viewer fell behind and its output is being
	// dropped. An EventResync follows once it has read what was queued.
	EventDropped
	// EventResync carries in Data the terminal's dump to repaint from (as
	// Subscribe returns it): the viewer replaces what it shows with it, and
	// output continues after it with nothing lost or repeated.
	EventResync
	// EventDriver says who drives the size (DriverID, empty when nobody),
	// what the size is (Cols × Rows) and where the terminal is open
	// (OpenOn, OpenID). Sent on subscribing and whenever any of it changes.
	EventDriver
	// EventExit says the process ended (ExitCode). It is the viewer's last
	// event.
	EventExit
)

// Event is one thing a viewer receives.
type Event struct {
	Kind     EventKind
	Data     []byte
	DriverID string
	// OpenOn is the device where the terminal is open (empty when it is
	// open on no device), and OpenID the id of its viewer there (empty
	// while that device is away).
	OpenOn     string
	OpenID     string
	Cols, Rows uint16
	ExitCode   int
}

// SubscribeOptions describe a new viewer.
type SubscribeOptions struct {
	// ID names the viewer (the client id of terminal_driver).
	ID string
	// Device is the device the viewer is on, the same on each of its
	// connections. Where the terminal is open is a device: when that
	// device's viewer goes, the terminal stays open there, and the
	// device's open view gets it back on subscribing (Resume). Empty for a
	// client with no device that comes back (a command-line client, whose
	// connection is all it is): the terminal open on it is open on no
	// device once it goes.
	Device string
	// Cols and Rows are the viewer's size (zero when unknown).
	Cols, Rows uint16
	// Drive takes the terminal on subscribing: the viewer drives and the
	// terminal is open on its device. A viewer also drives, without
	// opening the terminal, when nobody else does and the terminal is open
	// on no device.
	Drive bool
	// Resume says the device's view of the terminal is open and the
	// terminal was open on it (a subscription made again after a
	// reconnection): when the terminal is still open on its device, it is
	// open on this viewer now, the device's newest connection, even while
	// an older one has not gone yet. A viewer with neither Drive nor
	// Resume (a preview) only watches.
	Resume bool
	// MaxQueued is how much output may wait for this viewer before it is
	// dropped (DefaultViewerQueue when zero).
	MaxQueued int
	// AllowEnded subscribes also when the process already ended (a project
	// process): instead of ErrClosed, Subscribe returns the dump of the
	// last screen and a viewer whose only event is EventExit. Sessions
	// leave it off.
	AllowEnded bool
	// Replace is a viewer of the same client that this one replaces (a
	// subscription made again): it goes in the same step, quietly, and
	// when it drove (or had the terminal open) this one does, so the
	// terminal is never announced without a driver in between.
	Replace *Viewer
	// MaxDump is the most bytes a dump for this viewer may take (the one
	// Subscribe returns and every EventResync's), so that it fits in the
	// client's frame; the oldest history lines that do not fit are left
	// out (see dumpWithin in dump.go). Zero is no limit.
	MaxDump int
}

// Subscribe adds a viewer and returns it with the dump to show first (Dump,
// taken once the viewer's size was applied when it drives); the viewer's
// events continue exactly where the dump ends. Once the process ended it
// returns ErrClosed, unless opts.AllowEnded.
func (t *Terminal) Subscribe(opts SubscribeOptions) (*Viewer, []byte, error) {
	if opts.MaxQueued <= 0 {
		opts.MaxQueued = DefaultViewerQueue
	}
	opts.Cols, opts.Rows = ClampSize(opts.Cols, opts.Rows)
	if r := opts.Replace; r != nil && r.t != t {
		// A viewer of another terminal (the slot's process was started
		// again): it only ends.
		r.Close()
		opts.Replace = nil
	}
	stable := opts.Device != ""
	if !stable {
		opts.Device = opts.ID
	}
	v := &Viewer{
		t:         t,
		id:        opts.ID,
		device:    opts.Device,
		stable:    stable,
		cols:      opts.Cols,
		rows:      opts.Rows,
		maxQueued: opts.MaxQueued,
		maxDump:   opts.MaxDump,
		notify:    make(chan struct{}, 1),
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	v.seq = t.seq
	drove, opened := false, false
	if r := opts.Replace; r != nil {
		if _, ok := t.viewers[r]; ok {
			delete(t.viewers, r)
			drove, opened = t.driver == r, t.open == r
			if drove {
				t.driver = nil
			}
			if opened {
				t.open = nil
			}
		}
		r.end()
	}
	if t.ended {
		if !opts.AllowEnded {
			return nil, nil, ErrClosed
		}
		// Not added to the viewers: nothing else will happen to it, and
		// Input, Drive and Resize answer ErrClosed.
		v.joined = Event{Kind: EventDriver, Cols: t.cols, Rows: t.rows}
		v.queue = []Event{{Kind: EventExit, ExitCode: t.exitCode}}
		v.final = true
		v.signal()
		return v, t.screen.dumpWithin(v.maxDump), nil
	}
	t.viewers[v] = struct{}{}
	// The device's open view comes back on a new connection: the terminal
	// is the device's, so that is not taking it from anyone.
	returns := opts.Resume && t.openDevice == v.device
	v.viewing = opts.Drive || opts.Resume
	switch {
	case opts.Drive || opened || returns:
		t.openLocked(v)
	case drove || (t.driver == nil && t.openDevice == ""):
		// Nobody drives and the terminal is open on no device: the size
		// is this viewer's. While a device that is away has it, its size
		// stays.
		t.setDriverLocked(v)
	}
	v.joined = t.driverEventLocked()
	snapshot := t.screen.dumpWithin(v.maxDump)
	t.broadcastDriverLocked()
	return v, snapshot, nil
}

// openLocked opens the terminal on v's device: v takes it and drives.
func (t *Terminal) openLocked(v *Viewer) {
	t.open = v
	t.setOpenDeviceLocked(v.device)
	v.viewing = true
	t.setDriverLocked(v)
}

// heirLocked is the viewer the terminal open on v passes to when v goes:
// the newest other one of v's device that has its view of the terminal
// open (it subscribed with Drive or Resume, or took it), nil when there is
// none.
func (t *Terminal) heirLocked(v *Viewer) *Viewer {
	var heir *Viewer
	for w := range t.viewers {
		if w != v && w.device == v.device && w.viewing && (heir == nil || w.seq > heir.seq) {
			heir = w
		}
	}
	return heir
}

func (t *Terminal) setDriverLocked(v *Viewer) {
	t.driver = v
	if v.cols > 0 && v.rows > 0 {
		_ = t.resizeLocked(v.cols, v.rows)
	}
}

func (t *Terminal) resizeLocked(cols, rows uint16) error {
	cols, rows = ClampSize(cols, rows)
	if cols == 0 || rows == 0 {
		return errors.New("term: invalid size")
	}
	if cols == t.cols && rows == t.rows {
		return nil
	}
	// With no process yet (NewWaiting) only the size is kept: the process
	// starts at it.
	if t.proc != nil {
		if err := t.proc.Resize(cols, rows); err != nil {
			return err
		}
	}
	t.cols, t.rows = cols, rows
	t.screen.resize(int(cols), int(rows))
	return nil
}

// driverEventLocked is the EventDriver of the terminal as it is now.
func (t *Terminal) driverEventLocked() Event {
	ev := Event{Kind: EventDriver, Cols: t.cols, Rows: t.rows, OpenOn: t.openDevice}
	if t.driver != nil {
		ev.DriverID = t.driver.id
	}
	if t.open != nil {
		ev.OpenID = t.open.id
	}
	return ev
}

func (t *Terminal) broadcastDriverLocked() {
	ev := t.driverEventLocked()
	for v := range t.viewers {
		v.pushDriver(ev)
	}
}

// resync ends a viewer's lag: it gets the dump as it is now, and output is
// queued for it again from this point.
func (t *Terminal) resync(v *Viewer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.lagging || v.final {
		return
	}
	v.lagging = false
	v.queue = append(v.queue, Event{Kind: EventResync, Data: t.screen.dumpWithin(v.maxDump)})
	v.signal()
}

// Viewer is one subscriber of a terminal. Its events are read with Next.
type Viewer struct {
	t       *Terminal
	id      string
	device  string // SubscribeOptions.Device, or its ID
	maxDump int    // SubscribeOptions.MaxDump
	seq     uint64 // the order it subscribed in
	// joined is who drove and the terminal's size once it subscribed.
	joined Event

	// Guarded by t.mu.
	cols, rows uint16
	// stable: SubscribeOptions.Device was given, and the device can come
	// back (Forget).
	stable bool
	// viewing: its view of the terminal is open (it subscribed with Drive
	// or Resume, or took the terminal), so the terminal may pass to it
	// from another viewer of its device (heirLocked).
	viewing bool

	mu        sync.Mutex
	queue     []Event
	queued    int // output bytes in queue
	maxQueued int
	lagging   bool // output is dropped until the queue is read
	final     bool // the last event is queued
	dropped   uint64
	notify    chan struct{}
}

// ID is the viewer's id.
func (v *Viewer) ID() string { return v.id }

// Joined is the terminal's EventDriver when the viewer subscribed, with the
// dump Subscribe returned: who drove (empty when nobody did), its size and
// where it was open; what the answer to a subscription says.
func (v *Viewer) Joined() Event {
	return v.joined
}

// Dropped is how many output bytes this viewer lost by falling behind.
func (v *Viewer) Dropped() uint64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.dropped
}

func (v *Viewer) signal() {
	select {
	case v.notify <- struct{}{}:
	default:
	}
}

func (v *Viewer) pushOutput(chunk []byte) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.final {
		return
	}
	if v.lagging {
		v.dropped += uint64(len(chunk))
		return
	}
	if v.queued+len(chunk) > v.maxQueued {
		v.lagging = true
		v.dropped += uint64(len(chunk))
		v.queue = append(v.queue, Event{Kind: EventDropped})
		v.signal()
		return
	}
	if n := len(v.queue); n > 0 && v.queue[n-1].Kind == EventOutput && len(v.queue[n-1].Data)+len(chunk) <= maxCoalesce {
		// Shared chunks have cap == len, so this append copies into a
		// buffer only this viewer owns.
		v.queue[n-1].Data = append(v.queue[n-1].Data, chunk...)
	} else {
		v.queue = append(v.queue, Event{Kind: EventOutput, Data: chunk})
	}
	v.queued += len(chunk)
	v.signal()
}

func (v *Viewer) pushDriver(ev Event) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.final {
		return
	}
	// Only the latest driver state matters.
	if n := len(v.queue); n > 0 && v.queue[n-1].Kind == EventDriver {
		v.queue[n-1] = ev
	} else {
		v.queue = append(v.queue, ev)
	}
	v.signal()
}

func (v *Viewer) finish(ev Event) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.final {
		return
	}
	v.queue = append(v.queue, ev)
	v.final = true
	v.signal()
}

// Next returns the viewer's next event, waiting for one. After the last event
// (EventExit) or Close it returns io.EOF.
func (v *Viewer) Next(ctx context.Context) (Event, error) {
	for {
		v.mu.Lock()
		if len(v.queue) > 0 {
			ev := v.queue[0]
			v.queue[0] = Event{}
			v.queue = v.queue[1:]
			if ev.Kind == EventOutput {
				v.queued -= len(ev.Data)
			}
			catchUp := v.lagging && len(v.queue) == 0
			v.mu.Unlock()
			if catchUp {
				v.t.resync(v)
			}
			return ev, nil
		}
		if v.final {
			v.mu.Unlock()
			return Event{}, io.EOF
		}
		lagging := v.lagging
		v.mu.Unlock()
		if lagging {
			v.t.resync(v)
			continue
		}
		select {
		case <-v.notify:
		case <-ctx.Done():
			return Event{}, ctx.Err()
		}
	}
}

// Input writes what the viewer typed and opens the terminal on its device
// (typing is using it: the viewer drives). Its terminal's reports
// (IsReport) are written and take nothing: the viewer's emulator sends them
// by itself. A terminal with no process yet drops what was typed.
func (v *Viewer) Input(data []byte) error {
	t := v.t
	t.mu.Lock()
	if t.ended {
		t.mu.Unlock()
		return ErrClosed
	}
	if _, ok := t.viewers[v]; !ok {
		t.mu.Unlock()
		return ErrClosed
	}
	if t.open != v && !IsReport(data) {
		t.openLocked(v)
		t.broadcastDriverLocked()
	}
	t.mu.Unlock()
	return t.typed(data)
}

// Drive opens the terminal on the viewer's device: it drives at cols × rows
// and the PTY is resized.
func (v *Viewer) Drive(cols, rows uint16) error {
	t := v.t
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.viewers[v]; !ok || t.ended {
		return ErrClosed
	}
	cols, rows = ClampSize(cols, rows)
	if cols > 0 && rows > 0 {
		v.cols, v.rows = cols, rows
	}
	t.openLocked(v)
	t.broadcastDriverLocked()
	return nil
}

// Resize records the viewer's size. It resizes the PTY only when the viewer
// drives; otherwise it is ignored and Resize returns false.
func (v *Viewer) Resize(cols, rows uint16) (applied bool, err error) {
	t := v.t
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.viewers[v]; !ok || t.ended {
		return false, ErrClosed
	}
	if cols == 0 || rows == 0 {
		return false, errors.New("term: invalid size")
	}
	cols, rows = ClampSize(cols, rows)
	v.cols, v.rows = cols, rows
	if t.driver != v {
		return false, nil
	}
	if cols != t.cols || rows != t.rows {
		if err := t.resizeLocked(cols, rows); err != nil {
			return false, err
		}
		t.broadcastDriverLocked()
	}
	return true, nil
}

// Forget says device can never come back (its pairing was revoked): a
// terminal open on it while it is away is open on no device now, and one
// open on a viewer of it is once that viewer goes. Nothing is resized.
func (t *Terminal) Forget(device string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for v := range t.viewers {
		if v.device == device {
			v.stable = false
		}
	}
	if t.open == nil && t.openDevice == device {
		t.setOpenDeviceLocked("")
		t.broadcastDriverLocked()
	}
}

// Terminal is the terminal the viewer watches.
func (v *Viewer) Terminal() *Terminal { return v.t }

// Close unsubscribes the viewer: its view closed, or its connection went.
// When it drove, nobody drives until another viewer types or asks to drive
// (or, with the terminal open on no device, subscribes). When the terminal
// was open on it, it passes to another viewer of its device whose view has
// it open; else it stays open on its device, which is away, until that
// device's view subscribes again (Resume) or another device takes it. A
// viewer without a device that comes back leaves it open on no device.
func (v *Viewer) Close() {
	t := v.t
	t.mu.Lock()
	unwatched := false
	if _, ok := t.viewers[v]; ok {
		delete(t.viewers, v)
		changed := false
		if t.driver == v {
			t.driver = nil
			changed = true
		}
		if t.open == v {
			t.open = nil
			switch heir := t.heirLocked(v); {
			case heir != nil:
				t.openLocked(heir)
			case !v.stable:
				t.setOpenDeviceLocked("")
			}
			changed = true
		}
		if changed {
			t.broadcastDriverLocked()
		}
		unwatched = len(t.viewers) == 0 && !t.ended && t.unwatched != nil
	}
	t.mu.Unlock()
	if unwatched {
		go t.unwatched()
	}
	v.end()
}

// end drops what waits for the viewer and makes Next return io.EOF.
func (v *Viewer) end() {
	v.mu.Lock()
	v.queue = nil
	v.queued = 0
	v.final = true
	v.signal()
	v.mu.Unlock()
}
