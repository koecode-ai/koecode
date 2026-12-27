// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// Typing is how prompts and answers are typed into the CLI's PTY
// (tuihooks.Typing).
type Typing = tuihooks.Typing

// DefaultTyping is Claude Code's timing, measured with CLI 2.1.322:
//
//   - ~2 KB in one write is taken for a paste and reaches the conversation
//     wrapped in <pasted_content id=…>, sometimes in several blocks; typed
//     in 128-byte pieces 10 ms apart it arrives whole and as typed text;
//   - while the REPL (re)mounts (at launch, after /clear) the tty is
//     briefly canonical and nobody reads it; the line discipline then throws
//     away the queue once it passes ~1 KB;
//   - a CLI that does not read for a moment finds all that waits at once:
//     it takes it for a paste, and an Enter among it for a line break (CLI
//     2.1.349). So every piece, and the Enter, waits until the CLI reads
//     its terminal: raw mode, and nothing typed before unread. RawModeWait
//     (15 s) is the deadline on the CLI: past it the prompt fails with
//     tuihooks.ErrTerminalNotReading and nothing more of it is typed, so a
//     prompt never arrives cut;
//   - the Enter goes 150 ms after the CLI read the last piece, past its
//     100 ms paste window, so it submits instead of being pasted;
//   - one Escape clears nothing in the input box, two in a row do, 0.2 s
//     apart (ClearGap);
//   - the CLI reads a lone ESC as the Escape key only once 50 ms pass with
//     no more input (longer while it is stalled); text sooner joins it, and
//     «[K» of «[KoeCode]» made ESC [ K (EscapeGap).
var DefaultTyping = tuihooks.DefaultTyping

// Keys the app types into the CLI.
const (
	keyEscape = "\x1b"
	// keyEscapeCSI is Escape as a CSI u sequence: the CLI reads it as the
	// Escape key (it interrupts a turn and, twice, empties the input box;
	// tried on CLI 2.1.325) and, unlike a lone ESC, it cannot join the
	// keys that follow it. The engine interrupts and clears with it.
	keyEscapeCSI = "\x1b[27u"
	// keySubmitAnswers picks «Submit answers», the first entry of the
	// screen the CLI shows after the last of several questions.
	keySubmitAnswers = "1"
)

var (
	// errCancelStoppedPrompt: Cancel only stopped prompts before their
	// Enter, and typed no Escape.
	errCancelStoppedPrompt = fmt.Errorf("claudecode: the cancel stopped a prompt being typed: %w", provider.ErrPromptStopped)
	errBadOption           = errors.New("claudecode: invalid option index")
)

// keyboard types into the CLI's PTY (tuihooks.Keyboard), whose input box
// it reads from the screen: it is the keyboard's Box.
type keyboard struct {
	*tuihooks.Keyboard
	// dirty (under the keyboard's lock): the input box may hold text that
	// is not a draft of the user's, as the prompt of a turn cancelled
	// before any output, which the CLI puts back, or a prompt of the
	// engine's the CLI never took (session.DiscardInput). The next prompt
	// empties it first (Clear).
	dirty bool
	// A user's stash may still be occupied. Only the CLI knows for sure.
	stashUsed bool
	// dropped is told what a dirty box holds before the next prompt
	// empties it: the prompt of a turn the CLI dropped, which the session
	// reports (session.boxDropped) when its watch did not yet.
	dropped func(box string)
}

// newKeyboard is a keyboard with typing's timing.
func newKeyboard(typing Typing) *keyboard {
	k := &keyboard{}
	k.Keyboard = tuihooks.NewKeyboard(typing, k)
	return k
}

// screenReader is a terminal whose screen can be read as text (the
// engine's term.Terminal).
type screenReader interface {
	ScreenText() []string
}

// errInputNotEmpty: the input box holds text that could not be emptied,
// so the prompt is not typed (it would be glued to it).
var errInputNotEmpty = errors.New("claudecode: the agent's input box holds text that could not be cleared")

// scrolledRule is a rule of an input box taller than the CLI shows: it
// scrolls the box and its rule says how many rows are hidden past it,
// «─── ↑ 16 more ─────» above or «─── ↓ 5 more ─────» below (seen on CLI
// 2.1.349 and 2.1.351).
var scrolledRule = regexp.MustCompile(`^─── ([↑↓] \S+ more)(?: |$)`)

// inputBox is the text of the CLI's input box on a screen: the rows
// between its two rules, the first starting with «❯» (seen on CLI 2.1.325;
// continuation rows are indented by two spaces). A box scrolled past its
// first row shows no «❯»: its upper rule (scrolledRule) tells it. What the
// rules of a scrolled box say is hidden stands for those rows in the text,
// so it is never empty nor the whole of what was typed. found is false
// when no box shows, as while a menu or dialog is open.
func inputBox(rows []string) (text string, found bool) {
	// hidden is what a scrolled rule says, "" for a whole one.
	rule := func(r string) (hidden string, ok bool) {
		if m := scrolledRule.FindStringSubmatch(r); m != nil {
			return m[1], true
		}
		return "", strings.HasPrefix(r, "────")
	}
	for i := len(rows) - 1; i > 0; i-- {
		above, ok := rule(rows[i-1])
		first, start := strings.CutPrefix(rows[i], "❯")
		if !ok || !start && !strings.HasPrefix(above, "↑") {
			continue
		}
		lines := []string{above, strings.TrimSpace(first)}
		for _, r := range rows[i+1:] {
			if below, ok := rule(r); ok {
				lines = append(lines, below)
				break
			}
			lines = append(lines, strings.TrimSpace(r))
		}
		return strings.TrimSpace(strings.Join(lines, "\n")), true
	}
	return "", false
}

// InputBoxText is inputBox for a screen read outside the package (the
// recordings of the real CLI's cancels).
func InputBoxText(rows []string) (text string, found bool) { return inputBox(rows) }

// boxState reads the input box: known is false when the terminal cannot
// be read or shows no box.
func boxState(p provider.PTY) (text string, known bool) {
	sr, ok := p.(screenReader)
	if !ok {
		return "", false
	}
	return inputBox(sr.ScreenText())
}

// clearBox empties the input box when it shows text: Escapes ClearGap
// apart (two in a row clear it; the first may pair with an earlier one),
// the box read again after each, stopping once it is empty. On an empty
// box two Escapes open the CLI's Rewind menu, so none is typed unless the
// screen shows text. It reports whether the box is empty afterwards, or
// not known to hold anything. The keyboard's lock is held.
func (k *keyboard) clearBox(ctx context.Context, p provider.PTY) (bool, error) {
	for range 3 {
		if text, known := boxState(p); !known || text == "" {
			return true, nil
		}
		if k.Asking() {
			// An Escape would refuse what the CLI asks.
			return false, tuihooks.ErrAsking
		}
		if err := k.Write(ctx, p, keyEscapeCSI); err != nil {
			return false, err
		}
		if err := tuihooks.Sleep(ctx, k.Typing.ClearGap); err != nil {
			return false, err
		}
	}
	text, known := boxState(p)
	return !known || text == "", nil
}

// Clear empties a dirty box before a prompt (tuihooks.Box): read once the
// gap after the Escape passed, since the CLI puts the prompt of a turn it
// dropped back within it (about 50 ms after the Escape,
// testdata/interrupt/dropped and no-output), told to dropped, and emptied
// (clearBox). A box that could not be emptied stops the prompt
// (errInputNotEmpty). The keyboard's lock is held.
func (k *keyboard) Clear(ctx context.Context, p provider.PTY) error {
	if !k.dirty {
		return nil
	}
	if err := k.AfterEscape(ctx); err != nil {
		return err
	}
	if box, known := boxState(p); known && k.dropped != nil {
		k.dropped(box)
	}
	empty, err := k.clearBox(ctx, p)
	if err != nil {
		return err
	}
	if !empty {
		return errInputNotEmpty
	}
	k.dirty = false
	return nil
}

// Free is provider.ErrInputInUse when the input box shows text before a
// message is typed (tuihooks.Box), read ClearGap after a client's last
// keys, which may not show on the screen yet. The keyboard's lock is held.
func (k *keyboard) Free(ctx context.Context, p provider.PTY) error {
	box, known, err := k.readBox(ctx, p)
	if known && box != "" {
		return provider.ErrInputInUse
	}
	return err
}

func (k *keyboard) readBox(ctx context.Context, p provider.PTY) (string, bool, error) {
	if d := k.Typing.ClearGap - k.SinceClientKey(); d > 0 {
		if err := tuihooks.Sleep(ctx, d); err != nil {
			return "", false, err
		}
	}
	text, known := boxState(p)
	return text, known, nil
}

// ClientKeys runs at the actual terminal write, for every device. A Ctrl+S
// in a paste also counts: overwriting a possible stash is irreversible.
func (k *keyboard) ClientKeys(data []byte) {
	// Once the user edits a leftover it is no longer ours to clear.
	k.dirty = false
	if bytes.Contains(data, []byte(keyStash)) || bytes.Contains(data, []byte("\x1b[115;5u")) {
		k.stashUsed = true
	}
}

const keyStash = "\x13"

// Prepare uses Claude's own editor to preserve hidden rows and attachments.
// The same redraw gap as Free and Clear applies to the stash toggle.
func (k *keyboard) Prepare(ctx context.Context, p provider.PTY) (func() bool, error) {
	text, known, err := k.readBox(ctx, p)
	if err != nil {
		return nil, err
	}
	if !known && k.ClientInput() {
		return nil, provider.ErrInputInUse
	}
	if text == "" {
		return nil, nil
	}
	if k.stashUsed || k.Asking() {
		return nil, provider.ErrInputInUse
	}
	k.stashUsed = true
	if err := k.Write(ctx, p, keyStash); err != nil {
		return nil, err
	}
	// Finish the toggle even if a concurrent cancel stopped the prompt.
	// Returning the rollback lets the caller restore before releasing keys.
	_ = tuihooks.Sleep(context.Background(), k.Typing.ClearGap)
	if text, known := boxState(p); !known || text != "" {
		return nil, provider.ErrInputInUse
	}
	k.stashUsed = false
	return func() bool {
		// Never toggle over text left by a partial write or a dialog.
		k.stashUsed = true
		_ = tuihooks.Sleep(context.Background(), k.Typing.ClearGap)
		if text, known := boxState(p); !known || text != "" || k.Asking() {
			return false
		}
		if k.Write(context.Background(), p, keyStash) != nil {
			return false
		}
		_ = tuihooks.Sleep(context.Background(), k.Typing.ClearGap)
		if restored, visible := boxState(p); !visible || restored == "" {
			return false
		}
		// A failed write may have marked the editor dirty. What is in
		// it now belongs to the user and must survive the next Clear.
		k.dirty, k.stashUsed = false, false
		return true
	}, nil
}

// Joined reports that the input box, read from the screen once a message
// was typed, holds it and more (tuihooks.Box, foreignText).
func (k *keyboard) Joined(p provider.PTY, keys string) bool {
	box, known := boxState(p)
	return known && foreignText(box, keys)
}

// Left marks the box dirty: a prompt, or part of one, stays in it
// (tuihooks.Box).
// The keyboard's lock is held.
func (k *keyboard) Left() { k.dirty = true }

// foreignText: the input box, read from the screen, holds the prompt typed
// (keys) and more. Spaces are left out, as the screen wraps the lines; a
// box that does not show the prompt at all is no proof of anything.
func foreignText(box, keys string) bool {
	squash := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)
	}
	b, typed := squash(box), squash(keys)
	return b != typed && strings.Contains(b, typed)
}

// cancel types the Escape that interrupts a turn. The input box may then
// hold the turn's prompt (the CLI puts back the prompt of a turn with no
// output yet): it is dirty, and the next prompt checks it first.
func (k *keyboard) cancel(ctx context.Context) error {
	p, err := k.Terminal()
	if err != nil {
		return err
	}
	k.Lock()
	defer k.Unlock()
	if err := k.Write(ctx, p, keyEscapeCSI); err != nil {
		return err
	}
	k.dirty = true
	return nil
}

// clearDropped empties the input box of the prompt the CLI put back when it
// dropped a turn (dropwatch.go), the box seen showing it, so the next
// prompt is not glued to it. A box that no longer shows it is left as it
// is: the next prompt emptied it already, and what it holds now is not
// the dropped prompt. The box stays dirty when it could not be emptied.
func (k *keyboard) clearDropped(ctx context.Context, p provider.PTY, seen string) {
	k.Lock()
	defer k.Unlock()
	if box, known := boxState(p); known && boxSquash(box) != boxSquash(seen) {
		return
	}
	if empty, err := k.clearBox(ctx, p); err == nil && empty {
		k.dirty = false
	}
}

// PermissionKeys are the keys that answer a permission request: «1» allow,
// «2» always (plus Enter after a pause when the CLI shows a rule menu), and
// Escape to refuse it, a permission or an AskUserQuestion. An option of
// its own is its number. The refusal is no option's number: where «No»
// is depends on the dialog, and on 2.1.337 «3», once the CLI's refusal,
// is «Yes, and switch to auto mode» when auto mode can be used («No» is
// «4»). Escape and «No» refuse alike (measured on 2.1.337; Escape in
// testdata/interrupt/refused and refused-engine): the CLI ends the turn
// with its Interrupt hook, reason permission_denied (interrupt.go).
// Allowing an AskUserQuestion types nothing (keys ""): its options answer it
// (QuestionKeys), and «1» there would pick the first option unseen.
func PermissionKeys(a provider.PermissionAnswer, question, alwaysRule bool) (keys string, then []string, err error) {
	switch {
	case a.Option != nil:
		if *a.Option < 0 {
			return "", nil, errBadOption
		}
		return strconv.Itoa(*a.Option + 1), nil, nil
	case question && a.Granted:
		return "", nil, nil
	case a.Granted && a.Always:
		if alwaysRule {
			return "2", []string{tuihooks.KeyEnter}, nil
		}
		return "2", nil, nil
	case a.Granted:
		return "1", nil, nil
	default:
		return keyEscape, nil, nil
	}
}

// QuestionKeys is the answer to an AskUserQuestion: the option's number, one
// key press; then, for the last answer of several questions, «1» on the CLI's
// «Submit answers» screen, after a pause (a single question is done with its
// answer, and that «1» would land in the prompt box).
func QuestionKeys(a provider.QuestionAnswer) (keys string, then []string, err error) {
	if a.Option < 0 {
		return "", nil, errBadOption
	}
	keys = strconv.Itoa(a.Option + 1)
	if a.Submit {
		then = []string{keySubmitAnswers}
	}
	return keys, then, nil
}
