// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// Dialogs of the CLI that only its terminal shows, and that the user answers
// there; a prompt typed while one is open would answer it instead:
//
//   - the folder-trust dialog. The CLI shows it before any hook runs (the
//     folder's hooks are not trusted yet), at the root of any git
//     repository not yet accepted (CLI 2.1.322); the SessionStart hook that
//     follows the answer ends it;
//   - the first-use dialogs of a newly installed CLI («Try the new
//     fullscreen renderer?»), shown after SessionStart, all ending in
//     «Enter to confirm · Esc to cancel». A prompt typed then answers the
//     dialog and is lost;
//   - the dialog that asks which account a running conversation goes on
//     with after a /login with another account (from 2.1.333). It has no
//     hook and its options are only on the screen, so it is one more
//     dialog of the agent the user answers in the terminal; its text is
//     not read to make a question of it.
//
// A CLI that reports its state (programstatus.go) says when the
// folder-trust dialog is open, and the screen is read only for the
// first-use dialogs, which it does not report. One that does not is read
// for both.
//
// While one is open no prompt is typed: prompts wait in order and go once it
// closes. They wait the same way while the CLI asks the user something its
// hooks or its reports tell (a permission, a question, an elicitation:
// tuihooks.Session.Asking), also one cut off because the CLI asked while it
// was typed (tuihooks.ErrAsking). Nothing is answered for the user (they do
// not want those shortcuts); the session shows the wait (EvDialog) and the user answers in
// the agent's terminal.
//
// The CLI takes input only once it draws its input box: SessionStart comes
// before the REPL, and a dialog the CLI shows at its start (a first-use
// dialog, the fullscreen renderer's offer) comes in its place, after
// SessionStart and with no report of its state. So the process's first
// SessionStart says the CLI runs (EvStarted) only once its screen shows the
// input box and no dialog (awaitInput, inputReady); until then the session
// is still starting, and a dialog shown meanwhile is one of its start
// (startup_dialog), which the user answers in the terminal. Measured on CLI
// 2.1.325 to 2.1.345 with its default renderer: the box is hidden while a
// dialog shows. Not measured with its fullscreen renderer.

// folderTrustMarkers are phrases of the folder-trust dialog; either one is
// enough. The CLI is English-only.
var folderTrustMarkers = []string{
	"Is this a project you created or one you trust",
	"Accessing workspace:",
}

// dialogFooter ends every selection dialog of the CLI.
const dialogFooter = "Enter to confirm · Esc to cancel"

// dialogTail is how much of the recent output is searched.
const dialogTail = 8192

// dialogTrailing is how much text may follow a dialog's footer while it is
// still open: the CLI draws the footer last and only moves the cursor after
// it; once the dialog closes the REPL draws its input box and hints there.
const dialogTrailing = 16

// DefaultDialogPoll is how often the agent's terminal is looked at.
const DefaultDialogPoll = 500 * time.Millisecond

var (
	termOSC  = regexp.MustCompile("\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)")
	termCSI  = regexp.MustCompile("\x1b\\[[0-9;?<>=]*[ -/]*[@-~]")
	termESC  = regexp.MustCompile("\x1b[@-_]")
	termRuns = regexp.MustCompile(`\s+`)
)

// terminalPlainText is terminal output as plain text: escape sequences
// become a space (the CLI moves the cursor between words) and runs of
// whitespace collapse.
func terminalPlainText(b []byte) string {
	s := string(b)
	s = termOSC.ReplaceAllString(s, " ")
	s = termCSI.ReplaceAllString(s, " ")
	s = termESC.ReplaceAllString(s, " ")
	return termRuns.ReplaceAllString(s, " ")
}

// detectDialog is the dialog the recent output shows. The folder-trust
// dialog only counts when trust is set: before the conversation started
// (the SessionStart hook came), from a CLI that does not report it.
func detectDialog(out []byte, trust bool) provider.Dialog {
	if len(out) > dialogTail {
		out = out[len(out)-dialogTail:]
	}
	text := terminalPlainText(out)
	if trust {
		for _, m := range folderTrustMarkers {
			if strings.Contains(text, m) {
				return provider.DialogFolderTrust
			}
		}
	}
	text = strings.ToLower(text)
	if i := strings.LastIndex(text, strings.ToLower(dialogFooter)); i >= 0 &&
		len(strings.TrimSpace(text[i+len(dialogFooter):])) <= dialogTrailing {
		return provider.DialogOther
	}
	return provider.DialogNone
}

// dialogWatch follows the dialogs of the session's agent terminal and holds
// the prompts typed while one is open.
type dialogWatch struct {
	poll time.Duration
	// emit reports a change of dialog, with where it was read: the CLI's
	// report (SignalProtocol) or its screen (SignalTerminal).
	emit func(provider.Dialog, provider.WaitSignal)
	// typePrompt types a prompt that waited; opened tells whether it
	// opened a turn (no other ran).
	typePrompt func(ctx context.Context, text string, guarded bool) (opened bool, err error)
	// asking reports whether the CLI asks the user something that is no
	// dialog of the watch's (tuihooks.Session.Asking).
	asking func() bool

	mu      sync.Mutex
	pty     provider.PTY
	started bool
	// status: the CLI reports its state; statusDialog is the dialog it
	// reports open.
	status       bool
	statusDialog provider.Dialog
	dialog       provider.Dialog
	signal       provider.WaitSignal
	// queue is in the order the prompts were sent; sent counts them.
	queue  []queuedPrompt
	sent   int
	typing bool // a goroutine is typing the queue
	closed bool
	stop   chan struct{}
	// awaiting: the process's first SessionStart came and the CLI has not
	// shown its input box yet (awaitInput); ready is called once it does.
	awaiting bool
	ready    func()
}

// queuedPrompt is a prompt that waits for a dialog to close, or for the
// user's answer; failed, when set, hears that typing it failed (whether it
// opened a turn, and why). Without it the prompt is the engine's own command
// (ReloadKnowledge), which a cancel does not withdraw (drop).
type queuedPrompt struct {
	text string
	// order is its place among the prompts sent.
	order int
	// cut: part of it is in the input box, which must show before it is
	// typed again: the box is emptied first (keyboard.Clear).
	cut bool
	// guarded: never glued to the user's draft (typePrompt).
	guarded bool
	failed  func(opened bool, err error)
}

func newDialogWatch(poll time.Duration, emit func(provider.Dialog, provider.WaitSignal), typePrompt func(context.Context, string, bool) (bool, error), asking func() bool) *dialogWatch {
	if poll <= 0 {
		poll = DefaultDialogPoll
	}
	return &dialogWatch{poll: poll, emit: emit, typePrompt: typePrompt, asking: asking, stop: make(chan struct{})}
}

// attach starts watching the agent's terminal.
func (w *dialogWatch) attach(p provider.PTY) {
	w.mu.Lock()
	w.pty = p
	w.mu.Unlock()
	go w.run(p)
}

func (w *dialogWatch) run(p provider.PTY) {
	tick := time.NewTicker(w.poll)
	defer tick.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-p.Done():
			return
		case <-tick.C:
		}
		w.check()
	}
}

// sessionStarted records the SessionStart hook: the folder-trust dialog is
// over.
func (w *dialogWatch) sessionStarted() {
	w.mu.Lock()
	w.started = true
	if w.statusDialog == provider.DialogFolderTrust {
		w.statusDialog = provider.DialogNone
	}
	w.mu.Unlock()
	w.check()
}

// awaitInput makes the watch call ready once the CLI takes input: its
// screen shows the input box and no dialog (inputReady). It reports false,
// and arms nothing, when the CLI's screen cannot be read (no terminal
// attached, or one that is not a screen): then SessionStart alone says the
// CLI runs.
func (w *dialogWatch) awaitInput(ready func()) bool {
	w.mu.Lock()
	if _, ok := w.pty.(screenReader); !ok || w.closed {
		w.mu.Unlock()
		return false
	}
	w.awaiting, w.ready = true, ready
	w.mu.Unlock()
	return true
}

// stopAwaiting ends the wait of awaitInput without calling ready: a later
// hook of the CLI's says it runs.
func (w *dialogWatch) stopAwaiting() {
	w.mu.Lock()
	w.awaiting, w.ready = false, nil
	w.mu.Unlock()
}

// inputReady reports whether the CLI's screen shows its input box: the CLI
// is at its prompt, with no dialog in front of it. w.mu is held.
func (w *dialogWatch) inputReady() bool {
	sr, ok := w.pty.(screenReader)
	if !ok {
		return true
	}
	_, found := inputBox(sr.ScreenText())
	return found
}

// hasStarted reports whether the SessionStart hook came.
func (w *dialogWatch) hasStarted() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.started
}

// reported records the dialog the CLI reports open (DialogNone once it
// reports another state); from the first report the folder-trust dialog
// is no longer read from the screen. The folder-trust dialog lasts until
// SessionStart, as when it is read: the CLI reports idle once it is
// answered, before its first hook.
func (w *dialogWatch) reported(d provider.Dialog) {
	w.mu.Lock()
	w.status = true
	if d != provider.DialogNone || w.started || w.statusDialog != provider.DialogFolderTrust {
		w.statusDialog = d
	}
	w.mu.Unlock()
	w.check()
}

// check looks at the terminal now and, when the dialog changed, reports it
// and, once none is open, types the prompts that waited.
func (w *dialogWatch) check() provider.Dialog {
	w.mu.Lock()
	if w.pty == nil || w.closed {
		d := w.dialog
		w.mu.Unlock()
		return d
	}
	d, sig := w.statusDialog, provider.SignalProtocol
	if d == provider.DialogNone {
		d, sig = detectDialog(w.pty.Scrollback(), !w.started && !w.status), provider.SignalTerminal
	}
	if d == provider.DialogNone {
		sig = provider.SignalNone
	}
	changed := d != w.dialog || sig != w.signal
	w.dialog, w.signal = d, sig
	flush := !w.typing && w.mayFlush()
	if flush {
		w.typing = true
	}
	if changed {
		// Under the lock, so changes are reported in order (emit does not
		// block).
		w.emit(d, sig)
	}
	var ready func()
	if w.awaiting && w.started && d == provider.DialogNone && w.inputReady() {
		ready = w.ready
		w.awaiting, w.ready = false, nil
	}
	w.mu.Unlock()
	if ready != nil {
		ready()
	}
	if flush {
		go w.flush()
	}
	return d
}

// mayFlush reports whether the first prompt that waits can be typed now.
// w.mu is held.
func (w *dialogWatch) mayFlush() bool {
	return len(w.queue) > 0 && w.dialog == provider.DialogNone && !w.asking() && (!w.queue[0].cut || w.inputReady())
}

// requeue puts back q, whose typing the CLI's asking stopped with err, in
// its place. It reports false when something else stopped it.
func (w *dialogWatch) requeue(q queuedPrompt, err error) bool {
	if !errors.Is(err, tuihooks.ErrAsking) {
		return false
	}
	if _, left := errors.AsType[*provider.PromptLeftError](err); left {
		q.cut = true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	at, _ := slices.BinarySearchFunc(w.queue, q.order, func(x queuedPrompt, order int) int { return x.order - order })
	w.queue = slices.Insert(w.queue, at, q)
	return true
}

// send types text now, or queues it while a dialog is open, the CLI asks
// the user something or earlier prompts still wait (they keep their order).
// It reports whether it queued it; then the caller does not see the error of
// typing it, and failed hears it instead. A guarded prompt is not queued for
// what the CLI asks (tuihooks.ErrAsking): the engine sends it again.
func (w *dialogWatch) send(ctx context.Context, text string, guarded bool, failed func(opened bool, err error)) (queued bool, err error) {
	d := w.check()
	asking := w.asking()
	if asking && guarded {
		return false, tuihooks.ErrAsking
	}
	w.mu.Lock()
	w.sent++
	q := queuedPrompt{text: text, order: w.sent, guarded: guarded, failed: failed}
	if d != provider.DialogNone || asking || len(w.queue) > 0 || w.typing {
		w.queue = append(w.queue, q)
		w.mu.Unlock()
		return true, nil
	}
	w.mu.Unlock()
	_, err = w.typePrompt(ctx, text, guarded)
	if !guarded && w.requeue(q, err) {
		return true, nil
	}
	return false, err
}

// flush types the queued prompts in order while no dialog is open and the
// CLI asks nothing.
func (w *dialogWatch) flush() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-w.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	for {
		w.mu.Lock()
		if w.closed || !w.mayFlush() {
			w.typing = false
			w.mu.Unlock()
			return
		}
		q := w.queue[0]
		w.queue = w.queue[1:]
		w.mu.Unlock()
		if opened, err := w.typePrompt(ctx, q.text, q.guarded); err != nil && !w.requeue(q, err) && q.failed != nil {
			q.failed(opened, err)
		}
		// A dialog may have opened meanwhile.
		w.check()
	}
}

// drop withdraws the prompts that wait: a cancel stopped them before they
// reached the agent. Each hears why (failed). It reports how many it
// dropped. The engine's own commands stay.
func (w *dialogWatch) drop(why error) int {
	w.mu.Lock()
	var dropped, kept []queuedPrompt
	for _, q := range w.queue {
		if q.failed != nil {
			dropped = append(dropped, q)
		} else {
			kept = append(kept, q)
		}
	}
	w.queue = kept
	w.mu.Unlock()
	for _, q := range dropped {
		q.failed(!strings.HasPrefix(strings.TrimSpace(q.text), "/"), why)
	}
	return len(dropped)
}

// close stops watching and drops the prompts that waited.
func (w *dialogWatch) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		w.closed = true
		w.queue = nil
		close(w.stop)
	}
}
