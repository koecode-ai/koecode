// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
)

// Typing is how prompts and answers are typed into the agent's PTY:
//
//   - a long write is taken for a paste, so text goes in pieces of
//     PieceBytes, Interval apart;
//   - while the agent's interface (re)mounts its tty is briefly canonical
//     and nobody reads it; the line discipline then throws away the queue
//     once it passes ~1 KB. In raw mode, an agent busy for a moment reads
//     all that waits in one go and takes it for a paste, where the Enter
//     is one more line break. So every piece, and the Enter, waits until
//     the agent reads its terminal (provider.PTY.Canonical: raw mode, and
//     nothing typed before unread), polled every RawModePoll. RawModeWait
//     is the deadline on the agent: past it the prompt fails with
//     ErrTerminalNotReading and nothing more of it is typed, so a prompt
//     never arrives cut;
//   - the Enter goes SubmitDelay after the agent read the last piece, past
//     its paste window, so it submits instead of being pasted;
//   - Press types the keys after the first ConfirmDelay apart (a menu that
//     must take the first key before the next).
type Typing struct {
	BracketedPaste bool
	// DraftEnd moves the insertion point before appending a user paste.
	DraftEnd     string
	PieceBytes   int
	Interval     time.Duration
	SubmitDelay  time.Duration
	RawModeWait  time.Duration
	RawModePoll  time.Duration
	ConfirmDelay time.Duration
	// ClearGap paces the keys that empty an agent's input box and the
	// reads of the box that follow each, for an agent whose box is read
	// (Box).
	ClearGap time.Duration
	// EscapeGap is how long nothing is typed after an Escape: a terminal
	// interface reads a lone ESC as the Escape key only once some time
	// passes with no more input; text sooner joins it as an escape
	// sequence.
	EscapeGap time.Duration
}

// DefaultTyping is the common timing, which each agent's provider says it
// measured for its CLI.
var DefaultTyping = Typing{
	DraftEnd:     "\x1b[1;5F", // Ctrl+End
	PieceBytes:   128,
	Interval:     10 * time.Millisecond,
	SubmitDelay:  150 * time.Millisecond,
	RawModeWait:  15 * time.Second,
	RawModePoll:  50 * time.Millisecond,
	ConfirmDelay: 150 * time.Millisecond,
	ClearGap:     200 * time.Millisecond,
	EscapeGap:    150 * time.Millisecond,
}

// Keys every terminal interface reads alike.
const (
	// KeyEnter submits a prompt.
	KeyEnter = "\r"
	// KeyBackspace deletes the character before the cursor.
	KeyBackspace = "\x7f"
)

// ErrTerminalNotReading: the agent's terminal did not take input. Nobody
// read it past Typing.RawModeWait: its tty stayed canonical, as while its
// interface mounts, or what was typed stayed unread. So the prompt was not
// typed, or not further than what was already written: a canonical tty
// throws away input past about 1 KB, and an Enter read together with the
// text does not submit it. It is a typing failure, neither
// provider.ErrBusy nor provider.ErrInputInUse.
var ErrTerminalNotReading = errors.New("tuihooks: the agent's terminal did not take input (nothing read it)")

var (
	// ErrNoPTY: the agent's terminal is not attached (Keyboard.Attach).
	ErrNoPTY = errors.New("tuihooks: the agent's terminal is not attached")
	// ErrStoppedByCancel: a cancel stopped the prompt before its Enter;
	// nothing of it reached the agent, which runs no turn for it.
	ErrStoppedByCancel = fmt.Errorf("tuihooks: a cancel stopped the prompt before it was sent: %w", provider.ErrNoTurn)
	// ErrAsking: the agent asks the user something (Session.Asking), so a
	// prompt is not typed, or not further: its keys would answer. It is
	// provider.ErrBusy, for the engine to send the prompt again.
	ErrAsking = fmt.Errorf("tuihooks: the agent is asking the user: %w", provider.ErrBusy)
	// ErrEmptyPrompt: a prompt with nothing to type.
	ErrEmptyPrompt = errors.New("tuihooks: empty prompt")
)

// Box is the agent's input box, for an agent whose provider reads it: what
// the keyboard asks it around a prompt it types. The keyboard calls it
// with its lock held, so its state may be guarded by that lock; it types
// through Write, Erase and AfterEscape.
type Box interface {
	// ClientKeys observes client writes, including those held during typing.
	// An empty notification invalidates ownership of leftovers immediately
	// while an Escape is still ambiguous. Only confirmed keys carry bytes.
	ClientKeys(data []byte)
	// Prepare parks a user's draft until submission or rollback.
	Prepare(ctx context.Context, p provider.PTY) (restore func() bool, err error)
	// Clear runs before the first key of a prompt: it may empty what the
	// engine left in the box (a prompt cut off, or one the agent put back).
	// An error stops the prompt with nothing of it typed.
	Clear(ctx context.Context, p provider.PTY) error
	// Free runs, for a guarded prompt, EscapeGap after the last Escape and
	// before the first key: provider.ErrInputInUse when the box holds text
	// of the user's.
	Free(ctx context.Context, p provider.PTY) error
	// Joined reports, for a prompt typed whole and before its
	// Enter, that the box holds keys and more: the user's text glued to it.
	Joined(p provider.PTY, keys string) bool
	// Left records that the typing ended with keys of it in the box: the
	// next prompt's Clear empties it.
	Left()
}

// Keyboard types into the agent's PTY. Everything typed goes through its
// lock, so a permission answer never lands inside a prompt being typed.
type Keyboard struct {
	// Typing is its timing; set it before typing.
	Typing Typing
	box    Box
	// asking reports whether the agent asks the user something
	// (Session.Asking, set by NewSession); nil never does. It must not
	// wait for the keyboard.
	asking func() bool

	mu  sync.Mutex // held while typing
	ptm sync.Mutex // guards pty
	pty provider.PTY
	// lastEscape (under mu): when an Escape was last typed, by the engine
	// or a client; nothing is typed until EscapeGap after it.
	lastEscape time.Time
	// held are the clients' keys that came while the engine types a
	// prompt: they reach the PTY after its Enter, in order.
	held heldKeys
	// cut (under mu) is what a prompt cut off left in the input box of an
	// agent whose box is not read (box nil): the next prompt erases it.
	cut string

	// tm guards prompts: the prompts being typed, or waiting to be, that
	// have not reached their Enter. A cancel stops them (StopTyping).
	tm      sync.Mutex
	prompts map[*typingPrompt]struct{}
}

// NewKeyboard is a keyboard with typing's timing and the agent's input
// box, nil when its provider reads none.
func NewKeyboard(typing Typing, box Box) *Keyboard {
	return &Keyboard{Typing: typing, box: box}
}

// Lock takes the keyboard's lock, held while anything is typed: what the
// agent's provider does with the box between prompts takes it too.
func (k *Keyboard) Lock() { k.mu.Lock() }

// Unlock releases the keyboard's lock.
func (k *Keyboard) Unlock() { k.mu.Unlock() }

// Asking reports whether the agent asks the user something: a key typed now
// that is no answer of the user's could answer it.
func (k *Keyboard) Asking() bool { return k.asking != nil && k.asking() }

// AwaitTyped returns once the prompt being typed, if any, was submitted or
// stopped. An agent that waits for the engine's answer to a hook before it
// asks the user (PreToolUse) is answered after it: what it asks then does
// not show between that prompt's keys and its Enter.
func (k *Keyboard) AwaitTyped() {
	k.mu.Lock()
	defer k.mu.Unlock()
}

// typingPrompt is a prompt TypeText types, until its Enter. stop ends its
// typing (stopped records that a cancel did); done is closed once TypeText
// returned.
type typingPrompt struct {
	stop    context.CancelFunc
	stopped bool
	done    chan struct{}
}

// startPrompt records a prompt about to be typed; its typing waits on the
// context it returns, which a cancel ends.
func (k *Keyboard) startPrompt(ctx context.Context) (*typingPrompt, context.Context) {
	ctx, stop := context.WithCancel(ctx)
	tp := &typingPrompt{stop: stop, done: make(chan struct{})}
	k.tm.Lock()
	if k.prompts == nil {
		k.prompts = map[*typingPrompt]struct{}{}
	}
	k.prompts[tp] = struct{}{}
	k.tm.Unlock()
	return tp, ctx
}

// submitting is the point past which a cancel no longer stops tp: it
// reports false when one already did.
func (k *Keyboard) submitting(tp *typingPrompt) bool {
	k.tm.Lock()
	defer k.tm.Unlock()
	delete(k.prompts, tp)
	return !tp.stopped
}

// endPrompt records that TypeText returned for tp.
func (k *Keyboard) endPrompt(tp *typingPrompt) {
	k.tm.Lock()
	delete(k.prompts, tp)
	k.tm.Unlock()
	tp.stop()
	close(tp.done)
}

// StopTyping stops every prompt being typed, or waiting to be, before its
// Enter, and waits until each erased what it typed. It reports whether it
// stopped any.
func (k *Keyboard) StopTyping(ctx context.Context) (bool, error) {
	k.tm.Lock()
	var done []chan struct{}
	for tp := range k.prompts {
		tp.stopped = true
		tp.stop()
		done = append(done, tp.done)
	}
	k.tm.Unlock()
	for _, d := range done {
		select {
		case <-d:
		case <-ctx.Done():
			return true, ctx.Err()
		}
	}
	return len(done) > 0, nil
}

// heldKeys holds the keys clients type while a prompt is typed in pieces,
// so they never land inside it and no client's input waits for it.
type heldKeys struct {
	mu   sync.Mutex
	cond sync.Cond // on mu: a client's write past the check ended
	// prompts are the prompts being typed or about to be: while there is
	// one, clients' keys are held.
	prompts int
	// writing are the clients' writes that passed the check before a
	// prompt began and have not reached the PTY yet: the prompt waits for
	// them.
	writing int
	typing  int // writes in flight excluding emulator reports
	keys    []heldWrite
	size    int
	// lastKey is when a client's keys last reached the PTY.
	lastKey     time.Time
	clientInput bool
	submitted   bool // client input included in a paste awaiting its hook
	stream      term.ClientKeys
}

type heldWrite struct {
	observe bool
	keys    []byte
	data    []byte
	write   func([]byte) error
}

// maxHeldKeys bounds the keys held during one prompt; past it a client's
// keys are refused (term.ErrInputFull), as a terminal that does not read.
const maxHeldKeys = 64 << 10

func (h *heldKeys) wait() {
	if h.cond.L == nil {
		h.cond.L = &h.mu
	}
	h.cond.Wait()
}

func (h *heldKeys) wake() {
	if h.cond.L == nil {
		h.cond.L = &h.mu
	}
	h.cond.Broadcast()
}

// escaped records the Escapes in keys typed now. mu is held.
func (k *Keyboard) escaped(keys []byte) {
	if bytes.IndexByte(keys, 0x1b) >= 0 {
		k.lastEscape = time.Now()
	}
}

// AfterEscape waits until EscapeGap has passed since the last Escape.
// The keyboard's lock is held.
func (k *Keyboard) AfterEscape(ctx context.Context) error {
	if k.lastEscape.IsZero() {
		return nil
	}
	return Sleep(ctx, time.Until(k.lastEscape.Add(k.Typing.EscapeGap)))
}

// Write types keys and records their Escapes. The keyboard's lock is held.
func (k *Keyboard) Write(ctx context.Context, p provider.PTY, keys string) error {
	err := p.WriteWait(ctx, []byte(keys))
	k.escaped([]byte(keys))
	return err
}

// ClientTyped is what a client types into the agent's terminal
// (term.Terminal.SetTypist). While a prompt is typed its keys are held and
// go after the prompt's Enter, in order (holdClients, releaseClients), so
// they never land inside it and the client does not wait; otherwise they
// go now, under the keyboard's lock, EscapeGap after an Escape.
func (k *Keyboard) ClientTyped(data []byte, write func([]byte) error) error {
	h := &k.held
	h.mu.Lock()
	if h.prompts > 0 {
		if h.size+len(data) > maxHeldKeys {
			h.mu.Unlock()
			return fmt.Errorf("tuihooks: too many keys typed while the engine types a prompt: %w", term.ErrInputFull)
		}
		data = bytes.Clone(data)
	}
	keys := h.stream.Feed(data)
	typed := len(keys) > 0
	observe := typed || h.stream.LoneEscape()
	if h.prompts > 0 {
		h.keys = append(h.keys, heldWrite{data: data, keys: keys, observe: observe, write: write})
		h.size += len(data)
		h.mu.Unlock()
		return nil
	}
	h.writing++
	if typed {
		h.typing++
	}
	h.mu.Unlock()
	k.mu.Lock()
	_ = k.AfterEscape(context.Background())
	if observe && k.box != nil {
		k.box.ClientKeys(keys)
	}
	err := write(data)
	k.escaped(data)
	k.mu.Unlock()
	h.mu.Lock()
	h.writing--
	if typed {
		h.typing--
		h.lastKey = time.Now()
		h.clientInput = true
	}
	h.wake()
	h.mu.Unlock()
	return err
}

// holdClients starts holding clients' keys for a prompt about to be typed,
// once the writes that came before it reached the PTY. mu is not held.
func (k *Keyboard) holdClients() {
	h := &k.held
	h.mu.Lock()
	h.prompts++
	for h.writing > 0 {
		h.wait()
	}
	h.mu.Unlock()
}

// releaseClients types the keys held during the prompt, in order, also
// those that come meanwhile, and stops holding them. mu is held.
func (k *Keyboard) releaseClients() {
	h := &k.held
	for {
		h.mu.Lock()
		keys := h.keys
		h.keys, h.size = nil, 0
		if len(keys) == 0 {
			h.prompts--
			h.mu.Unlock()
			return
		}
		h.mu.Unlock()
		typed := false
		for _, w := range keys {
			typed = typed || len(w.keys) > 0
			_ = k.AfterEscape(context.Background())
			if k.box != nil && w.observe {
				k.box.ClientKeys(w.keys)
			}
			_ = w.write(w.data)
			k.escaped(w.data)
		}
		if !typed {
			continue
		}
		h.mu.Lock()
		h.lastKey = time.Now()
		h.clientInput = true
		h.mu.Unlock()
	}
}

// ClientInput reports client input since the last acknowledged submission.
func (k *Keyboard) ClientInput() bool {
	k.held.mu.Lock()
	defer k.held.mu.Unlock()
	return k.held.clientInput || k.held.submitted || k.held.typing > 0 || k.held.stream.Pending()
}

// InputAccepted marks a structured acknowledgement from the agent.
func (k *Keyboard) InputAccepted() {
	k.held.mu.Lock()
	defer k.held.mu.Unlock()
	if k.held.submitted {
		// Keys that reached the PTY after Enter belong to the next draft.
		k.held.submitted = false
		return
	}
	k.held.clientInput = false
}

// SinceClientKey is how long ago a client's keys last reached the PTY.
func (k *Keyboard) SinceClientKey() time.Duration {
	k.held.mu.Lock()
	defer k.held.mu.Unlock()
	if k.held.lastKey.IsZero() {
		return time.Duration(1<<63 - 1)
	}
	return time.Since(k.held.lastKey)
}

// Attach types into p from now on.
func (k *Keyboard) Attach(p provider.PTY) {
	k.ptm.Lock()
	k.pty = p
	k.ptm.Unlock()
}

// Terminal is the PTY attached, ErrNoPTY when none is.
func (k *Keyboard) Terminal() (provider.PTY, error) {
	k.ptm.Lock()
	defer k.ptm.Unlock()
	if k.pty == nil {
		return nil, ErrNoPTY
	}
	return k.pty, nil
}

// TypedKeys is text as the keyboard types it (TypeText): its other control
// characters dropped (provider.TypedText), and every line break (CRLF, CR
// or LF) as LF, Ctrl+J, a new line that does not submit, because a
// carriage return would submit the text where it is.
func TypedKeys(text string) string {
	text = provider.TypedText(text)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// TypeText types text in pieces and submits it, as TypedKeys gives it: the
// one place where text reaches the agent's terminal, so none gets there with
// a control character that is a key. No key of it, nor its Enter, is typed
// while the agent does not read its terminal (waitReading): past RawModeWait
// it fails with ErrTerminalNotReading. Nor is any while the agent asks the
// user something (mayType): it fails with ErrAsking, and what was typed
// before stays, as erasing it would type into what the agent asks. Clients'
// keys are held from before the box is checked to after the Enter. guarded is a message the engine sends on
// its own (provider.Prompt.NewTurn), which is never submitted glued to the
// user's text: a box (Box) that holds text before it is typed, or more than
// it before its Enter, stops it with provider.ErrInputInUse, after erasing
// what was typed of it. Typing cut off once a piece was written may leave
// part of it in the box (Box.Left, provider.PromptLeftError). A cancel meanwhile (StopTyping) stops
// it before its Enter, erases what it typed and makes it
// ErrStoppedByCancel.
func (k *Keyboard) TypeText(ctx context.Context, text string, guarded bool) error {
	return k.typePrompt(ctx, provider.Prompt{Text: text, NewTurn: guarded})
}

func (k *Keyboard) typePrompt(ctx context.Context, prompt provider.Prompt) (err error) {
	guarded := prompt.NewTurn
	keys := TypedKeys(prompt.Text)
	if strings.TrimSpace(keys) == "" {
		return ErrEmptyPrompt
	}
	p, err := k.Terminal()
	if err != nil {
		return err
	}
	tp, stopCtx := k.startPrompt(ctx)
	defer k.endPrompt(tp)
	k.holdClients()
	k.mu.Lock()
	defer k.mu.Unlock()
	defer k.releaseClients()
	var typed string
	var restore func() bool
	defer func() {
		if restore == nil || err == nil {
			return
		}
		if !restore() {
			// The draft may still be parked. Show the terminal conflict
			// even when the underlying write failed for another reason.
			err = errors.Join(provider.ErrInputInUse, err)
		} else if left, ok := err.(*provider.PromptLeftError); ok {
			// The editor now holds the user's draft, not a failed write.
			err = left.Err
		}
	}()
	// Check again after taking the keyboard. Client writes may have
	// reached the PTY since PasteEditor checked readiness.
	const separator = " "
	join := k.Typing.BracketedPaste && k.ClientInput()
	if join && prompt.BindDraft == nil {
		return provider.ErrInputInUse
	}
	if join {
		// Record which draft this paste submits before more client keys
		// can queue behind it. A failed send drops its binding.
		prompt.BindDraft(separator)
		keys = separator + keys
	}
	err = k.typeKeys(ctx, stopCtx, p, keys, guarded, join, &typed, &restore)
	if !k.submitting(tp) {
		// Stopped before its Enter: the box is left as it was found.
		if typed != "" {
			if k.Asking() || k.Erase(context.Background(), p, typed) != nil {
				k.left(typed)
			}
		}
		return ErrStoppedByCancel
	}
	protect := k.box != nil && !guarded || k.Typing.BracketedPaste && prompt.BindDraft == nil
	if err == nil && protect && k.clientWaiting() {
		if err = k.Erase(ctx, p, typed); err == nil {
			return provider.ErrInputInUse
		}
	}
	if err == nil {
		if join {
			// A hook can arrive before WriteWait returns.
			k.held.mu.Lock()
			k.held.submitted, k.held.clientInput = true, false
			if k.held.stream.LoneEscape() && len(k.held.keys) == 0 {
				k.held.stream = term.ClientKeys{}
			}
			k.held.mu.Unlock()
		}
		err = p.WriteWait(ctx, []byte(KeyEnter))
		if err != nil && join {
			k.held.mu.Lock()
			k.held.submitted, k.held.clientInput = false, true
			k.held.mu.Unlock()
		}
	}
	if err != nil && !errors.Is(err, provider.ErrInputInUse) && typed != "" {
		k.left(typed)
		return &provider.PromptLeftError{Err: err}
	}
	return err
}

// clientWaiting checks the held queue at the submission boundary. Terminal
// replies aren't edits. Later keys are delivered after Enter as usual.
func (k *Keyboard) clientWaiting() bool {
	k.held.mu.Lock()
	defer k.held.mu.Unlock()
	for _, w := range k.held.keys {
		if len(w.keys) > 0 {
			return true
		}
	}
	return false
}

// left records that typed stays in the input box, for the next prompt to
// empty it. mu is held.
func (k *Keyboard) left(typed string) {
	if k.box != nil {
		k.box.Left()
		return
	}
	k.cut += typed
}

// typeKeys is TypeText up to its Enter: the box's checks around keys typed
// in pieces. typed is what of keys reached the PTY and is still in the
// box. Its waits end on stopCtx, its writes on ctx, so typed is always
// known. mu is held.
func (k *Keyboard) typeKeys(ctx, stopCtx context.Context, p provider.PTY, keys string, guarded, join bool, typed *string, restore *func() bool) error {
	// The box shows what was typed before only once the agent read it.
	if err := k.mayType(stopCtx, p); err != nil {
		return err
	}
	if k.box != nil {
		if err := k.box.Clear(stopCtx, p); err != nil {
			return err
		}
	} else if k.cut != "" {
		if err := k.Erase(ctx, p, k.cut); err != nil {
			return err
		}
		k.cut = ""
	}
	if err := k.AfterEscape(stopCtx); err != nil {
		return err
	}
	if k.box != nil {
		var err error
		if guarded {
			err = k.box.Free(stopCtx, p)
		} else {
			*restore, err = k.box.Prepare(stopCtx, p)
			if *restore != nil {
				// Enter restores the editor automatically. Even a draft first
				// observed on screen counts as client input from now on.
				k.held.mu.Lock()
				k.held.clientInput = true
				k.held.mu.Unlock()
			}
		}
		if err != nil {
			return err
		}
	}
	for i, piece := range TypingPieces(keys, k.Typing.PieceBytes) {
		if i > 0 {
			if err := Sleep(stopCtx, k.Typing.Interval); err != nil {
				return err
			}
		}
		if err := k.mayType(stopCtx, p); err != nil {
			return err
		}
		if i == 0 && join && k.Typing.DraftEnd != "" {
			if err := p.WriteWait(ctx, []byte(k.Typing.DraftEnd)); err != nil {
				return err
			}
			if err := k.mayType(stopCtx, p); err != nil {
				return err
			}
		}
		wire := piece
		if k.Typing.BracketedPaste {
			wire = "\x1b[200~" + piece + "\x1b[201~"
		}
		if err := p.WriteWait(ctx, []byte(wire)); err != nil {
			// Part of the piece may be in the box: it is dirty.
			*typed += piece
			return err
		}
		*typed += piece
	}
	// The paste window runs from when the agent read the last piece.
	if err := k.waitReading(stopCtx, p); err != nil {
		return err
	}
	if err := Sleep(stopCtx, k.Typing.SubmitDelay); err != nil {
		return err
	}
	if k.box != nil && k.box.Joined(p, keys) {
		if err := k.Erase(ctx, p, *typed); err != nil {
			return err
		}
		*typed = ""
		return provider.ErrInputInUse
	}
	// The Enter is a key too: a canonical tty would take it as the end of
	// a line nobody reads, and an agent that asks something as an answer.
	return k.mayType(stopCtx, p)
}

// mayType waits until the agent reads its terminal (waitReading), and
// fails with ErrAsking when it asks the user something. It comes right
// before each write of a prompt.
func (k *Keyboard) mayType(ctx context.Context, p provider.PTY) error {
	if err := k.waitReading(ctx, p); err != nil {
		return err
	}
	if k.Asking() {
		return ErrAsking
	}
	return nil
}

// Erase deletes keys, just typed, with one Backspace per character, in
// pieces: the cursor is right after them, so the rest of the box (the
// user's) stays. The keyboard's lock is held.
func (k *Keyboard) Erase(ctx context.Context, p provider.PTY, keys string) error {
	back := strings.Repeat(KeyBackspace, utf8.RuneCountInString(keys))
	for i, piece := range TypingPieces(back, k.Typing.PieceBytes) {
		if i > 0 {
			if err := Sleep(ctx, k.Typing.Interval); err != nil {
				return err
			}
		}
		if err := p.WriteWait(ctx, []byte(piece)); err != nil {
			return err
		}
	}
	return nil
}

// waitReading waits while the agent does not read its terminal
// (provider.PTY.Canonical: the tty is canonical, or what was typed before
// is unread), up to RawModeWait (the deadline on the agent), polling it
// every RawModePoll: neither has a notification. Past the deadline it
// returns ErrTerminalNotReading and the caller types nothing more.
func (k *Keyboard) waitReading(ctx context.Context, p provider.PTY) error {
	deadline := time.Now().Add(k.Typing.RawModeWait)
	for p.Canonical() {
		left := time.Until(deadline)
		if left <= 0 {
			return ErrTerminalNotReading
		}
		if err := Sleep(ctx, min(k.Typing.RawModePoll, left)); err != nil {
			return err
		}
	}
	return nil
}

// Press types keys as they are; with then, it types them after a pause
// (a menu that must take the first key before the next).
func (k *Keyboard) Press(ctx context.Context, keys string, then ...string) error {
	p, err := k.Terminal()
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.AfterEscape(ctx); err != nil {
		return err
	}
	if err := k.Write(ctx, p, keys); err != nil {
		return err
	}
	for _, more := range then {
		if err := Sleep(ctx, k.Typing.ConfirmDelay); err != nil {
			return err
		}
		if err := k.Write(ctx, p, more); err != nil {
			return err
		}
	}
	return nil
}

// TypingPieces splits text into pieces of at most maxBytes UTF-8 bytes, never
// inside a character. A character here is a rune with the marks, joiners and
// selectors that follow it; a single character longer than maxBytes is a
// piece of its own.
func TypingPieces(text string, maxBytes int) []string {
	if maxBytes <= 0 {
		maxBytes = DefaultTyping.PieceBytes
	}
	var pieces []string
	start, size := 0, 0
	for i := 0; i < len(text); {
		n := clusterLen(text[i:])
		if size+n > maxBytes && size > 0 {
			pieces = append(pieces, text[start:i])
			start, size = i, 0
		}
		size += n
		i += n
	}
	if size > 0 {
		pieces = append(pieces, text[start:])
	}
	return pieces
}

// clusterLen is the byte length of the character at the start of s: a rune
// plus the runes that cannot start a character (combining marks, variation
// selectors, a ZWJ and the rune it joins, the second regional indicator of
// a flag, emoji modifiers) and a CR's LF.
func clusterLen(s string) int {
	r, n := utf8.DecodeRuneInString(s)
	if r == '\r' && len(s) > 1 && s[1] == '\n' {
		return 2
	}
	regional := isRegionalIndicator(r)
	for n < len(s) {
		next, m := utf8.DecodeRuneInString(s[n:])
		switch {
		case next == '\u200d': // zero-width joiner
			n += m
			if n < len(s) {
				_, k := utf8.DecodeRuneInString(s[n:])
				n += k
			}
			continue
		case regional && isRegionalIndicator(next):
			regional = false
		case unicode.In(next, unicode.Mn, unicode.Me, unicode.Variation_Selector),
			next >= 0x1F3FB && next <= 0x1F3FF:
		default:
			return n
		}
		n += m
	}
	return n
}

func isRegionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// Sleep waits d, or until ctx ends (its error).
func Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
