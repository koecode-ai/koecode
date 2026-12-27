// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// readBuffer is the size of one read from the PTY.
const readBuffer = 32 << 10

// MaxCols and MaxRows bound a terminal's size, whoever asks for it (a
// client's terminal.subscribe, resize or drive, the engine itself): the
// emulator allocates every cell of its screens up front, under the
// terminal's lock, so a client asking for 65535×65535 would make it allocate
// tens of gigabytes. No real view comes near them: a 6K display in full
// screen with a 9 pt font is about 560×150.
const (
	MaxCols = 500
	MaxRows = 300
)

// ClampSize bounds a size to MaxCols×MaxRows; zero (unknown) stays zero.
// Every size that reaches a PTY or an emulator goes through it.
func ClampSize(cols, rows uint16) (uint16, uint16) {
	return min(cols, MaxCols), min(rows, MaxRows)
}

// drainAfterExit is how long the output pump may keep reading once the
// process group is gone (a process outside the group could still hold the
// PTY open) before the PTY is closed under it.
const drainAfterExit = time.Second

// Options configure a terminal.
type Options struct {
	// Recorder records the process group (may be nil).
	Recorder Recorder
	// Scrollback is how many history rows the terminal keeps
	// (DefaultScrollback when zero).
	Scrollback int
	// Logger gets the emulator's failures (slog.Default() when nil).
	Logger *slog.Logger
}

// Terminal is a process in a PTY with a VT emulator that keeps what it shows
// and its history, and its viewers. Every viewer gets all the output; one of
// them, the driver, sets the PTY size. The terminal is open on at most one
// device (see open): the viewer that took it last, which drives.
//
// A terminal made by NewWaiting has no process yet: it shows a text, drops
// what is typed into it and remembers the driver's size, until StartProcess
// gives it its process (at most once) or Close ends it.
type Terminal struct {
	slot Slot
	rec  Recorder // Options.Recorder, for StartProcess

	mu sync.Mutex
	// proc and in are nil while the terminal waits for its process
	// (NewWaiting); set once, under mu, by StartProcess.
	proc    *Process
	in      *inputQueue
	screen  *screen
	tail    *Ring // the latest raw output, for Scrollback
	viewers map[*Viewer]struct{}
	driver  *Viewer
	// open is the viewer where the terminal is open: the one that took it
	// last (Drive, a subscription with Drive, typing), or the newest of
	// its device after that one; it also drives. openDevice is its device,
	// kept while that device is away (open is nil after Close): the
	// device's open view gets the terminal back when it subscribes again
	// (Resume). Both are empty when the terminal is open on no device.
	open       *Viewer
	openDevice string
	// follow hears where the terminal is open (FollowOpenOn); nil when
	// nobody follows it.
	follow     *openFollow
	seq        uint64 // the last viewer's Viewer.seq
	cols, rows uint16
	ended      bool
	exitCode   int
	// closed: Close ended the terminal before it had a process.
	closed   bool
	observer func([]byte) // Spec.Observer
	// programStatus is Spec.ProgramStatus, and status what reads its
	// sequences (nil without it).
	programStatus func(ProgramStatus)
	status        *statusParser
	// notified are woken after each output chunk reached the screen
	// (NotifyOutput).
	notified map[chan<- struct{}]struct{}
	// typist is what viewers' input goes through, when set (SetTypist).
	typist    func(data []byte, write func([]byte) error) error
	unwatched func() // Spec.Unwatched

	pumpDone chan struct{}
	done     chan struct{}
}

// newTerminal is a terminal of slot with scr as its screen and no process.
func newTerminal(slot Slot, scr *screen, cols, rows uint16, rec Recorder) *Terminal {
	return &Terminal{
		slot:     slot,
		rec:      rec,
		screen:   scr,
		tail:     NewRing(0),
		viewers:  map[*Viewer]struct{}{},
		cols:     cols,
		rows:     rows,
		pumpDone: make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// StartTerminal runs spec in a PTY as the terminal of slot. With
// spec.Continue it continues that terminal's screen, after spec.Preface.
func StartTerminal(slot Slot, spec Spec, opts Options) (*Terminal, error) {
	var prev []byte
	var prevCols, prevRows uint16
	if spec.Continue != nil {
		prev, prevCols, prevRows = spec.Continue.dumpAndSize()
	}
	if spec.Cols == 0 || spec.Rows == 0 {
		spec.Cols, spec.Rows = 80, 24
		if spec.Continue != nil {
			spec.Cols, spec.Rows = prevCols, prevRows
		}
	}
	spec.Cols, spec.Rows = ClampSize(spec.Cols, spec.Rows)
	var scr *screen
	if spec.Continue != nil {
		// The dump, written to a clean emulator of the size it was taken
		// at, gives the same history, screen and modes (dump.go); then the
		// new size reflows it as the old terminal would have.
		scr = newScreen(int(prevCols), int(prevRows), opts.Scrollback, opts.Logger)
		scr.write(prev)
		scr.resize(int(spec.Cols), int(spec.Rows))
	} else {
		scr = newScreen(int(spec.Cols), int(spec.Rows), opts.Scrollback, opts.Logger)
	}
	if len(spec.Preface) > 0 {
		scr.write(spec.Preface)
	}
	if spec.Continue != nil && paintsWholeScreen {
		scr.scrollOut()
	}
	proc, err := Start(spec, opts.Recorder)
	if err != nil {
		return nil, err
	}
	t := newTerminal(slot, scr, spec.Cols, spec.Rows, opts.Recorder)
	t.observer = spec.Observer
	t.setProgramStatusLocked(spec.ProgramStatus)
	t.unwatched = spec.Unwatched
	t.runLocked(proc)
	return t, nil
}

// Waiting says what a terminal with no process shows (NewWaiting).
type Waiting struct {
	// Text is written to the screen, not to any process: what the viewers
	// see until the process starts. It stays on the screen then.
	Text []byte
	// Cols and Rows are the initial size (80×24 when zero), at most
	// MaxCols×MaxRows; the driver changes it as for any terminal, and the
	// process starts at the size the terminal has then.
	Cols, Rows uint16
	// Unwatched is Spec.Unwatched: it is called each time the last viewer
	// leaves, while the terminal waits and once its process runs (unless
	// StartProcess's spec sets another).
	Unwatched func()
}

// NewWaiting returns a terminal of slot that has no process: it shows
// w.Text, drops what is typed into it (Write, Viewer.Input), keeps the
// driver's size and has no exit status. StartProcess gives it its process;
// Close ends it for its viewers (EventExit) and nothing starts.
func NewWaiting(slot Slot, w Waiting, opts Options) *Terminal {
	if w.Cols == 0 || w.Rows == 0 {
		w.Cols, w.Rows = 80, 24
	}
	w.Cols, w.Rows = ClampSize(w.Cols, w.Rows)
	scr := newScreen(int(w.Cols), int(w.Rows), opts.Scrollback, opts.Logger)
	if len(w.Text) > 0 {
		scr.write(w.Text)
	}
	t := newTerminal(slot, scr, w.Cols, w.Rows, opts.Recorder)
	t.unwatched = w.Unwatched
	return t
}

// ErrStarted is StartProcess's error for a terminal that already has its
// process.
var ErrStarted = errors.New("term: the terminal already has its process")

// ErrWaiting is the error of what needs the process (WriteWait) on a
// terminal that does not have it yet (NewWaiting).
var ErrWaiting = errors.New("term: the terminal has no process yet")

// Waiting reports whether the terminal has no process yet and was not
// closed (NewWaiting, before StartProcess).
func (t *Terminal) Waiting() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.proc == nil && !t.ended
}

// StartProcess runs spec in a PTY as the process of a terminal made by
// NewWaiting, at the terminal's current size (spec.Cols and spec.Rows are
// ignored), with Options.Recorder; the screen keeps what it shows, and the
// process's output follows it. spec.Preface is written to the screen first;
// spec.Observer applies, and spec.Unwatched replaces Waiting.Unwatched when
// set; spec.Continue is refused. A terminal gets its process at most once:
// ErrStarted after a start, ErrClosed once closed.
func (t *Terminal) StartProcess(spec Spec) error {
	if spec.Continue != nil {
		return errors.New("term: a waiting terminal cannot continue another")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.ended:
		return ErrClosed
	case t.proc != nil:
		return ErrStarted
	}
	// The size cannot change while the process starts: the driver resizes
	// under mu.
	spec.Cols, spec.Rows = t.cols, t.rows
	proc, err := Start(spec, t.rec)
	if err != nil {
		return err
	}
	if len(spec.Preface) > 0 {
		t.screen.write(spec.Preface)
	}
	if paintsWholeScreen {
		t.screen.scrollOut()
	}
	t.observer = spec.Observer
	t.setProgramStatusLocked(spec.ProgramStatus)
	if spec.Unwatched != nil {
		t.unwatched = spec.Unwatched
	}
	t.runLocked(proc)
	return nil
}

// runLocked makes proc the terminal's process and starts reading it. t.mu
// is held, or t is not shared yet.
func (t *Terminal) runLocked(proc *Process) {
	t.proc = proc
	t.in = newInputQueue(proc, t.screen.log)
	go t.pump(proc, t.in)
	go t.reapPTY(proc)
}

// Slot is the terminal's slot.
func (t *Terminal) Slot() Slot { return t.slot }

// Process is the process in the PTY (for the provider's input handling); nil
// while the terminal waits for it (NewWaiting).
func (t *Terminal) Process() *Process {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.proc
}

// pump reads the PTY until it closes, feeds the emulator and hands the output
// to every viewer without ever waiting for one.
func (t *Terminal) pump(proc *Process, in *inputQueue) {
	buf := make([]byte, readBuffer)
	for {
		n, err := proc.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			t.output(chunk[:n:n])
		}
		if err != nil {
			break
		}
	}
	close(t.pumpDone)
	code := proc.ExitCode()
	in.stop()

	t.mu.Lock()
	t.endLocked(code)
	t.mu.Unlock()
}

// endLocked ends the terminal with code: every viewer gets EventExit and
// Done closes. t.mu is held; it runs once.
func (t *Terminal) endLocked(code int) {
	t.ended = true
	t.exitCode = code
	for v := range t.viewers {
		v.finish(Event{Kind: EventExit, ExitCode: code})
	}
	t.viewers = map[*Viewer]struct{}{}
	t.driver = nil
	t.open, t.openDevice = nil, ""
	close(t.done)
}

// reapPTY closes the PTY once the process group is gone and the pump had a
// moment to read what was left, so the pump never waits forever on a PTY
// held open by a process outside the group.
func (t *Terminal) reapPTY(proc *Process) {
	<-proc.Done()
	select {
	case <-t.pumpDone:
	case <-time.After(drainAfterExit):
	}
	_ = proc.Close()
}

// setProgramStatusLocked makes the terminal speak the Program Status
// Protocol to fn (Spec.ProgramStatus), or not when fn is nil. t.mu is
// held, or t is not shared yet.
func (t *Terminal) setProgramStatusLocked(fn func(ProgramStatus)) {
	t.programStatus, t.status = fn, nil
	if fn != nil {
		t.status = &statusParser{}
	}
}

func (t *Terminal) output(chunk []byte) {
	t.mu.Lock()
	var reports []ProgramStatus
	if t.status != nil {
		reports = t.status.feed(chunk)
		for _, r := range reports {
			if r.Probe && t.in != nil {
				// Before any viewer sees the probe, so this answer reaches
				// the program before a viewer's answer to the device
				// attributes query that follows it.
				_ = t.in.write(programStatusReply)
			}
		}
	}
	fn := t.programStatus
	t.outputLocked(chunk)
	t.mu.Unlock()
	for _, r := range reports {
		fn(r)
	}
}

// outputLocked hands chunk to the observer, the screen, the viewers and
// those NotifyOutput wakes. t.mu is held.
func (t *Terminal) outputLocked(chunk []byte) {
	if t.observer != nil {
		t.observer(chunk)
	}
	t.screen.write(chunk)
	t.tail.Write(chunk)
	for v := range t.viewers {
		v.pushOutput(chunk)
	}
	for ch := range t.notified {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// PasteMode returns the emulator's bracketed paste and cursor visibility flags.
func (t *Terminal) PasteMode() (bracketed, cursorVisible bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	em := t.screen.t
	return em.DecPrivateModes().BracketedPasteMode, !em.IsCursorHidden()
}

// NotifyOutput wakes ch, without blocking, each time output reached the
// screen, so a reader of the screen (ScreenText) acts on the program's
// output instead of polling it; ch should have room for one. stop ends it.
func (t *Terminal) NotifyOutput(ch chan<- struct{}) (stop func()) {
	t.mu.Lock()
	if t.notified == nil {
		t.notified = map[chan<- struct{}]struct{}{}
	}
	t.notified[ch] = struct{}{}
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		delete(t.notified, ch)
		t.mu.Unlock()
	}
}

// Write sends input to the PTY in order, without waiting for the process to
// read it: what a client types without watching the terminal. It does not
// change the driver, and goes through the typist (SetTypist). When the
// process left too much input unread it drops data and returns
// ErrInputFull. A terminal with no process yet (NewWaiting) drops it.
func (t *Terminal) Write(data []byte) error { return t.typed(data) }

// SetTypist makes what clients type (Write, Viewer.Input) go through fn,
// which writes it with write when it sees fit: the agent's provider types
// into the same terminal, and a client's keys must not land inside what it
// types. WriteWait, the provider's own writes, does not go through it.
func (t *Terminal) SetTypist(fn func(data []byte, write func([]byte) error) error) {
	t.mu.Lock()
	t.typist = fn
	t.mu.Unlock()
}

// typed writes what a client typed, through the typist when there is one.
// With no process yet it is dropped: nothing would read it, and keys typed
// blind must not reach the program once it starts.
func (t *Terminal) typed(data []byte) error {
	t.mu.Lock()
	fn, in, ended := t.typist, t.in, t.ended
	t.mu.Unlock()
	if in == nil {
		if ended {
			return ErrClosed
		}
		return nil
	}
	if fn == nil {
		return in.write(data)
	}
	return fn(data, in.write)
}

// WriteWait is Write that returns once data has reached the PTY (the
// process may not have read it yet), after every input queued before it.
// A prompt typed in pieces needs it to pace the pieces and the Enter that
// follows them. With no process yet (NewWaiting) it returns ErrWaiting.
func (t *Terminal) WriteWait(ctx context.Context, data []byte) error {
	t.mu.Lock()
	in, ended := t.in, t.ended
	t.mu.Unlock()
	if in == nil {
		if ended {
			return ErrClosed
		}
		return ErrWaiting
	}
	done, err := in.enqueue(data, true)
	if err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Canonical reports whether the process does not read its terminal now: it
// has it in canonical (line) mode (a full-screen program that reads keys
// puts it in raw mode), or input written before waits unread. False with
// no process.
func (t *Terminal) Canonical() bool {
	proc := t.Process()
	return proc != nil && proc.Canonical()
}

// Resize sets the PTY size from the engine itself (koecode run), keeping the
// driver; viewers are told the new size.
func (t *Terminal) Resize(cols, rows uint16) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended {
		return ErrClosed
	}
	if err := t.resizeLocked(cols, rows); err != nil {
		return err
	}
	t.broadcastDriverLocked()
	return nil
}

// Size is the PTY size (the size the process will start at, while the
// terminal waits for it).
func (t *Terminal) Size() (cols, rows uint16) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cols, t.rows
}

// Driver is who drives the size (empty when nobody) and the size.
func (t *Terminal) Driver() (id string, cols, rows uint16) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.driver != nil {
		id = t.driver.id
	}
	return id, t.cols, t.rows
}

// OpenOn is the device where the terminal is open (empty when it is open on
// no device) and the id of its viewer there (empty while that device is
// away). It is the terminal's own decision; whoever keeps it beyond the
// terminal's life follows it with FollowOpenOn.
func (t *Terminal) OpenOn() (device, id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open != nil {
		id = t.open.id
	}
	return t.openDevice, id
}

// Viewers is how many viewers are subscribed.
func (t *Terminal) Viewers() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.viewers)
}

// Scrollback is the latest raw output of the PTY (up to RawTail bytes), to
// search text in what the process wrote; what a viewer shows is Dump.
func (t *Terminal) Scrollback() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tail.Snapshot()
}

// Dump is what the terminal shows, re-serialised as ANSI: its history (up to
// Options.Scrollback rows), its screen and its modes (see dump.go). It is
// what Subscribe returns, and it is still there once the process ended.
func (t *Terminal) Dump() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.screen.dump()
}

// ScreenText is what the screen shows now, one plain-text row per line
// (trailing spaces removed); faint text, as a placeholder or a hint, reads
// as spaces.
func (t *Terminal) ScreenText() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.screen.text()
}

// dumpAndSize is Dump and the size it was taken at.
func (t *Terminal) dumpAndSize() ([]byte, uint16, uint16) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.screen.dump(), t.cols, t.rows
}

// Done is closed when the process ended and every viewer got EventExit.
func (t *Terminal) Done() <-chan struct{} { return t.done }

// Ended reports whether the terminal's process has ended.
func (t *Terminal) Ended() bool {
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

// Closed reports whether Close was called: once Done, whether the process
// ended because it was asked to rather than by itself. A terminal closed
// before it had a process is closed.
func (t *Terminal) Closed() bool {
	t.mu.Lock()
	proc, closed := t.proc, t.closed
	t.mu.Unlock()
	if proc == nil {
		return closed
	}
	return proc.Closed()
}

// ExitCode is the process's exit status, once Done; -1 for a terminal closed
// before it had a process.
func (t *Terminal) ExitCode() int {
	<-t.done
	return t.exitCode
}

// Close ends the process group (SIGHUP and SIGTERM, SIGKILL after the grace
// period) and returns once every viewer was told. A terminal with no
// process yet (NewWaiting) ends at once, with exit status -1, and never gets
// one.
func (t *Terminal) Close() error {
	t.mu.Lock()
	proc := t.proc
	if proc == nil {
		if !t.ended {
			t.closed = true
			t.endLocked(-1)
		}
		t.mu.Unlock()
		return nil
	}
	t.mu.Unlock()
	err := proc.Close()
	<-t.done
	return err
}
