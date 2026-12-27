// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// A turn the CLI drops: interrupted before the model answered anything,
// the CLI writes no interruption record and sends no Stop. It puts the
// turn's prompt back in its input box instead, and the prompt leaves its
// conversation (a later prompt takes the line before it as parent). That
// prompt back in the box is the only sign of it: no hook says the prompt
// was dropped. Measured on 2.1.337 (testdata/interrupt):
//
//   - an Escape once the model has the prompt and has not answered
//     (dropped): the CLI sends its Interrupt hook, which ends the turn
//     (interrupt.go), then puts the prompt back about 30 ms later. The
//     hook cannot tell this turn from one whose first text still streams
//     (streaming), which the CLI keeps: the transcript has neither when
//     the hook comes. So the box says it after the turn ended: the session
//     reports the prompt dropped (EvTurnInterrupted, Dropped), and the
//     engine marks it discarded in the chat;
//   - an Escape while the hooks still check the prompt (no-output: the
//     engine's Escape on its UserPromptSubmit), or one that cancels a
//     /compact (compact): the prompt never reached the model, there is no
//     Interrupt, and the prompt back in the box is the end of the turn.
//
// This is a fragile dependency: if the CLI stops putting the prompt back, or draws its
// box otherwise, a turn whose prompt never reached the model stays open.
// Retire it when Claude Code says it dropped the prompt (a field of its
// Interrupt hook, or a hook of its own, also for the Escapes that send no
// Interrupt).
//
// The session watches the box, reading it each time the CLI's terminal
// shows new output, and when it shows the prompt the CLI last took (also a
// /compact typed in its terminal, named by its PreCompact) it reports the
// turn dropped, and empties the box when the engine's Escape caused it.
// The watch goes on while the engine types its next prompt: a queued
// message goes as soon as the Interrupt ended the turn, before the prompt
// is back, and the keyboard reads a box the Escape left dirty only once
// the gap after the Escape passed (keyboard.typeKeys), reporting the
// dropped prompt it finds there if the watch did not yet (boxDropped).
//
// A turn the model answered is never dropped: its first answer read ends
// the watch and keeps any other from starting. An answer is the turn's by
// its prompt_id: a main-thread tool's hook names it, and an assistant
// message of the transcript is of the turn of the last line that named
// one (lineOf), so a late line of an interrupted turn does not answer the
// next one. The end of the turn some other way ends the watch too: a
// Stop, the next prompt once sent, the session's end.
//
// The engine's Escape arms the watch. A CLI that reports its state arms it
// too when it reports idle with a turn of its own running (programstatus.go):
// an Escape typed in its terminal, whose box is the user's to edit. That
// report says the turn ended, not how. So does the Interrupt hook, which
// arms it when nothing did.

// outputNotifier is a terminal that wakes a reader of its screen on each
// output (term.Terminal.NotifyOutput).
type outputNotifier interface {
	NotifyOutput(ch chan<- struct{}) (stop func())
}

// takenPrompt is a prompt the CLI took: its text as typed, and the
// client's id of it ("" when not known).
type takenPrompt struct {
	text, messageID string
}

// dropWatch keeps the prompt the CLI last took, whether the turn it opened
// is still running and was answered, and the watch an Escape armed for it.
type dropWatch struct {
	mu   sync.Mutex
	last takenPrompt
	// open: the prompt the CLI took last (its UserPromptSubmit, or the
	// PreCompact of a /compact) opened a turn that has not ended.
	open bool
	// promptID is the CLI's prompt_id of the turn the last prompt opened,
	// "" until its hook names it. linePrompt is the prompt_id of the last
	// main-thread line of the transcript that names one (a user line): the
	// assistant lines after it are of that turn.
	promptID, linePrompt string
	// answered: the model answered in the turn promptID names, so the CLI
	// keeps it.
	answered bool
	armed    *dropArm
}

// dropArm is one armed watch; done is closed when it is disarmed or
// fired. cancel: the engine's Escape armed it, so the box is the engine's
// to empty once it shows the prompt.
type dropArm struct {
	prompt takenPrompt
	cancel bool
	done   chan struct{}
}

// took records the prompt the CLI took last (its UserPromptSubmit, the
// manual PreCompact of a /compact, which has none, or the keyboard's
// Enter, whichever comes later; an id already known for the same text is
// kept). Another prompt disarms the watch; the hook of the prompt
// watched, which may come after the Escape, only names it. opens: the
// CLI's own hook says the prompt opened the turn of promptID (the
// keyboard's Enter does not: a local command opens none). An Enter with
// no turn of the CLI running starts the next turn all the same: no answer
// of a turn that ended counts for it, and its hook names it. An Enter
// while a turn of the CLI runs is a prompt the CLI queues behind that
// turn, not the turn's: the watch keeps the running turn's prompt, and a
// watch armed for it goes on. On an Escape the CLI shows the queued
// prompt in its box, flushes it into the running turn (only queued:
// tuihooks.PromptTurns), ends that turn with its Interrupt and runs the
// queued prompt as a turn of its own, whose hook then names it
// (testdata/queued).
func (w *dropWatch) took(text, messageID, promptID string, opens bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case !opens && w.open:
		return
	case opens:
		w.open, w.promptID, w.answered = true, promptID, false
	case !w.open:
		w.promptID, w.answered = "", false
	}
	same := func(p takenPrompt) bool { return boxSquash(p.text) == boxSquash(text) }
	if messageID == "" && same(w.last) {
		messageID = w.last.messageID
	}
	w.last = takenPrompt{text: text, messageID: messageID}
	switch {
	case w.armed == nil:
	case same(w.armed.prompt):
		if w.armed.prompt.messageID == "" {
			w.armed.prompt.messageID = messageID
		}
	default:
		w.disarmLocked()
	}
}

// typing records that the engine is about to type text. The watch goes on
// while it is typed, since the CLI may put the watched prompt back
// meanwhile, and took ends it once text is sent; unless text is the
// watched prompt itself, which the box could not tell from it.
func (w *dropWatch) typing(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.armed != nil && boxSquash(w.armed.prompt.text) == boxSquash(text) {
		w.disarmLocked()
	}
}

// arm starts the watch of the engine's Escape for the last prompt,
// replacing one armed before; nil when the CLI took no prompt yet.
func (w *dropWatch) arm() *dropArm {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.disarmLocked()
	return w.armLocked(true)
}

// armAtRest starts a watch for the turn the CLI said it ended without a
// Stop (its idle report): nil when no turn of its own runs or one is
// armed already (the engine's Escape caused it).
func (w *dropWatch) armAtRest() *dropArm {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.open || w.armed != nil {
		return nil
	}
	return w.armLocked(false)
}

// interrupted records the CLI's Interrupt hook: the turn ended. When the
// model answered nothing yet the CLI may have dropped it: a watch starts,
// unless one is armed already (the engine's Escape, the idle report).
func (w *dropWatch) interrupted() *dropArm {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open = false
	if w.armed != nil {
		return nil
	}
	return w.armLocked(false)
}

// answer records that the model answered in the turn of promptID (a
// main-thread tool's hook): when it is the turn of the last prompt the
// CLI keeps it, and the armed watch ends. A late answer of an earlier
// turn changes nothing.
func (w *dropWatch) answer(promptID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.answerLocked(promptID)
}

// lineOf records that the transcript reached a line of the turn of
// promptID ("" names none).
func (w *dropWatch) lineOf(promptID string) {
	if promptID == "" {
		return
	}
	w.mu.Lock()
	w.linePrompt = promptID
	w.mu.Unlock()
}

// lineAnswered records an assistant message read in the transcript: an
// answer in the turn of the line before it (lineOf).
func (w *dropWatch) lineAnswered() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.answerLocked(w.linePrompt)
}

func (w *dropWatch) answerLocked(promptID string) {
	if promptID != w.promptID {
		return
	}
	w.answered = true
	w.disarmLocked()
}

func (w *dropWatch) armLocked(cancel bool) *dropArm {
	if w.answered || strings.TrimSpace(w.last.text) == "" {
		return nil
	}
	w.armed = &dropArm{prompt: w.last, cancel: cancel, done: make(chan struct{})}
	return w.armed
}

// ended records the end of the CLI's turn (its Stop, the end of a
// /compact, the conversation's end): the armed watch ends.
func (w *dropWatch) ended() {
	w.mu.Lock()
	w.open = false
	w.disarmLocked()
	w.mu.Unlock()
}

// disarm ends the armed watch, if any.
func (w *dropWatch) disarm() {
	w.mu.Lock()
	w.disarmLocked()
	w.mu.Unlock()
}

func (w *dropWatch) disarmLocked() {
	if w.armed != nil {
		close(w.armed.done)
		w.armed = nil
	}
}

// shown fires the armed watch when box shows the prompt it waits for: the
// CLI dropped that prompt's turn, which ends. It gives the prompt, and
// whether the engine's Escape armed the watch.
func (w *dropWatch) shown(box string) (p takenPrompt, cancel, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.armed
	if a == nil || !boxShowsPrompt(box, a.prompt.text) {
		return takenPrompt{}, false, false
	}
	w.open = false
	w.disarmLocked()
	return a.prompt, a.cancel, true
}

// watchDropped arms the watch for the engine's Escape about to be typed.
func (s *session) watchDropped() { s.watchBox(s.drop.arm()) }

// boxDropped reports the turn dropped when box shows the prompt the armed
// watch waits for (shown), and whether the engine's Escape caused it. Two
// readers of the box call it, whichever sees the prompt first: the watch
// (watchBox), and the keyboard before it empties a box it found dirty
// (keyboard.dropped), when the engine types its next prompt.
func (s *session) boxDropped(box string) (cancel, ok bool) {
	p, cancel, ok := s.drop.shown(box)
	if ok {
		s.Queue.Push(provider.Event{Kind: provider.EvTurnInterrupted, Dropped: true, Time: time.Now(),
			AgentSessionID: s.AgentSessionID(), Text: p.text, MessageID: p.messageID})
	}
	return cancel, ok
}

// watchBox follows a, when not nil: on each output of the CLI's terminal
// it reads the input box, and when the box shows the prompt the CLI last
// took it reports the turn dropped and, for the engine's Escape, empties
// the box.
func (s *session) watchBox(a *dropArm) {
	if a == nil {
		return
	}
	p, err := s.kb.Terminal()
	if err != nil {
		s.drop.disarm()
		return
	}
	n, ok := p.(outputNotifier)
	if !ok {
		s.drop.disarm()
		return
	}
	wake := make(chan struct{}, 1)
	stop := n.NotifyOutput(wake)
	go func() {
		defer stop()
		for {
			select {
			case <-a.done:
				return
			case <-p.Done():
				s.drop.disarm()
				return
			case <-wake:
			}
			box, known := boxState(p)
			if !known {
				continue
			}
			if cancel, ok := s.boxDropped(box); ok {
				if cancel {
					s.kb.clearDropped(context.Background(), p, box)
				}
				return
			}
		}
	}()
}

// compactCommand is the /compact a manual PreCompact reports, with the
// instructions typed after it.
func compactCommand(instructions string) string {
	if strings.TrimSpace(instructions) == "" {
		return "/compact"
	}
	return "/compact " + instructions
}

// argumentHint is the hint the CLI shows after a slash command put back
// in its box («/compact  <optional custom summarization instructions>»,
// testdata/interrupt/compact).
var argumentHint = regexp.MustCompile(`\s+<[^<>]*>$`)

// boxShowsPrompt tells whether the input box shows prompt: the same text
// whatever its wrapping on the screen's rows, and for a slash command
// with or without the hint of its arguments.
func boxShowsPrompt(box, prompt string) bool {
	want := boxSquash(prompt)
	if want == "" {
		return false
	}
	if boxSquash(box) == want {
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(prompt), "/") && boxSquash(argumentHint.ReplaceAllString(box, "")) == want
}

// boxSquash is text as the box compares it: the keys typed for it, without
// white space (the screen wraps a long prompt over rows).
func boxSquash(text string) string {
	return strings.Join(strings.Fields(tuihooks.TypedKeys(text)), "")
}
