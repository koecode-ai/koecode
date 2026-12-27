// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The keys of `koecode client attach` and the agent's terminal: what the
// user types in the chat view, the answers to permissions and questions,
// and the switch to and from the terminal, which follows the user's size.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/wire/koewire"
)

// readKeys feeds the view with what the user types until the input ends
// or the view quits.
func (v *attachView) readKeys(in io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := in.Read(buf)
		if n > 0 {
			v.keys(buf[:n])
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				v.notice("cannot read the keyboard: " + err.Error())
			}
			if !v.watch {
				// Without input attach cannot take part; --watch goes on
				// (it may run with no input at all).
				v.quit()
			}
			return
		}
		if v.ctx.Err() != nil {
			return
		}
	}
}

// keys handles a chunk of input.
func (v *attachView) keys(b []byte) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.watch {
		// --watch only listens for the keys that leave.
		if slices.Contains(b, keyInt) || slices.Contains(b, keyEOF) {
			v.quit()
		}
		return
	}
	for len(b) > 0 {
		if v.terminal {
			// Everything goes to the agent but Ctrl-], which comes back.
			i := 0
			for i < len(b) && b[i] != keyTerminal {
				i++
			}
			if i > 0 {
				v.send(&koewire.TerminalIn{SessionID: v.session, Slot: agentSlot, Data: append([]byte(nil), b[:i]...)})
			}
			if i < len(b) {
				v.leaveTerminalLocked("")
				i++
			}
			b = b[i:]
			continue
		}
		c := b[0]
		b = b[1:]
		v.chatKey(c)
		if v.ctx.Err() != nil {
			return
		}
	}
}

// chatKey handles one byte typed in the chat.
func (v *attachView) chatKey(c byte) {
	if v.esc > 0 {
		// An escape sequence (arrows and the like): skipped.
		if v.esc == 1 && c != '[' && c != 'O' {
			v.esc = 0
		} else if v.esc > 1 && c >= 0x40 && c <= 0x7e {
			v.esc = 0
		} else {
			v.esc++
		}
		return
	}
	if len(v.line) == 0 && v.pending() != nil && v.answerKey(c) {
		return
	}
	switch c {
	case '\r', '\n':
		text := strings.TrimSpace(string(v.line))
		v.line = v.line[:0]
		if text == "" {
			v.redrawLocked()
			return
		}
		v.printLocked("› " + text)
		id := client.NewMessageID()
		v.sent[key(id)] = true
		_, _ = attachCall(v, koewire.RPCSessionSend,
			&koewire.SessionSendParams{SessionID: v.session, MessageID: id, Text: text})
	case keyTerminal:
		v.enterTerminalLocked()
	case keyCancel:
		v.printLocked("(interrupting the turn)")
		_, _ = attachCall(v, koewire.RPCSessionCancel, &koewire.SessionCancelParams{SessionID: v.session})
	case keyInt:
		if len(v.line) > 0 {
			v.line = v.line[:0]
			v.redrawLocked()
			return
		}
		v.quit()
	case keyEOF:
		if len(v.line) == 0 {
			v.quit()
		}
	case keyEsc:
		v.esc = 1
	case keyDel, keyBS:
		if len(v.line) > 0 {
			_, size := utf8.DecodeLastRune(v.line)
			v.line = v.line[:len(v.line)-size]
			v.redrawLocked()
		}
	default:
		if c < 0x20 {
			return
		}
		v.line = append(v.line, c)
		if v.tty && (c < utf8.RuneSelf || utf8.FullRune(v.line[lastRuneStart(v.line):])) {
			v.redrawLocked()
		}
	}
}

func lastRuneStart(b []byte) int {
	i := len(b) - 1
	for i > 0 && !utf8.RuneStart(b[i]) {
		i--
	}
	return i
}

// answerKey answers the open prompt with key c, if it is one of its keys.
func (v *attachView) answerKey(c byte) bool {
	p := v.pending()
	if q := p.Question; q != nil {
		if c < '0' || c > '9' {
			return false
		}
		n := int(c - '0')
		if int(q.CurrentIndex) < len(q.Questions) && n >= len(q.Questions[q.CurrentIndex].Options) {
			v.printLocked(fmt.Sprintf("(no option %d)", n))
			return true
		}
		v.printLocked(fmt.Sprintf("(answering option %d)", n))
		_, _ = attachCall(v, koewire.RPCQuestionAnswer,
			&koewire.QuestionAnswerParams{SessionID: v.session, RequestID: p.RequestID, QuestionIndex: q.CurrentIndex, OptionIndex: int64(n)})
		return true
	}
	var decision koewire.PermissionAnswerParamsDecision
	switch c {
	case 'y', 'Y':
		decision = koewire.PermissionAnswerParamsDecisionAllow
		v.printLocked("(allowing)")
	case 'a', 'A':
		decision = koewire.PermissionAnswerParamsDecisionAllowAlways
		v.printLocked("(allowing always)")
	case 'n', 'N':
		decision = koewire.PermissionAnswerParamsDecisionDeny
		v.printLocked("(denying)")
	default:
		return false
	}
	_, _ = attachCall(v, koewire.RPCPermissionAnswer,
		&koewire.PermissionAnswerParams{SessionID: v.session, RequestID: p.RequestID, Decision: decision})
	return true
}

// subscribe subscribes c to the agent's terminal as a driver among several
// viewers and paints its scrollback.
func (v *attachView) subscribe(ctx context.Context, c *client.Conn) error {
	cols, rows, drive := v.cols, v.rows, true
	ctx, cancel := context.WithTimeout(ctx, attachCallTimeout)
	defer cancel()
	res, err := client.Call(ctx, c, koewire.RPCTerminalSubscribe,
		&koewire.TerminalSubscribeParams{SessionID: v.session, Slot: agentSlot, Cols: &cols, Rows: &rows, Drive: &drive})
	if err != nil {
		return err
	}
	v.driver = client.Deref(res.DriverClientID)
	if !v.json {
		v.write("\x1b[2J\x1b[H")
		_, _ = v.out.Write(res.Buffer)
		return nil
	}
	// With --json, the screen it subscribed to (the scrollback, base64) as
	// a line of its own: scripts read the agent's dialogs from it.
	data, err := json.Marshal(struct {
		Type    string                           `json:"type"`
		Message *koewire.TerminalSubscribeResult `json:"message"`
	}{"terminal.subscribed", res})
	if err == nil {
		_, _ = v.out.Write(append(data, '\n'))
	}
	return nil
}

func (v *attachView) enterTerminalLocked() {
	if v.terminal {
		return
	}
	v.readSize()
	if !v.json {
		if v.tty {
			v.write("\r\x1b[K")
		}
		v.write("[agent terminal: Ctrl-] goes back to the chat]\n")
	}
	v.terminal = true
	c := v.stream.Conn()
	if c == nil {
		v.leaveTerminalLocked("not connected to the engine")
		return
	}
	if err := v.subscribe(v.ctx, c); err != nil {
		v.leaveTerminalLocked("cannot open the agent's terminal: " + errorText(err, true))
	}
}

// leaveTerminalLocked goes back to the chat and shows what came meanwhile.
func (v *attachView) leaveTerminalLocked(why string) {
	if !v.terminal {
		return
	}
	v.terminal = false
	if why == "" {
		_, _ = attachCall(v, koewire.RPCTerminalUnsubscribe,
			&koewire.TerminalUnsubscribeParams{SessionID: v.session, Slot: agentSlot})
	}
	if v.json {
		return
	}
	v.write("\x1b[0m\n")
	lines := []string{"[back to the chat]"}
	if why != "" {
		lines = []string{"[" + why + "]"}
	}
	if v.driver != "" && v.driver != v.myID {
		lines = append(lines, "(the terminal's size was driven by client "+v.driver+")")
	}
	lines = append(lines, v.queued...)
	v.queued = nil
	if p := v.pending(); p != nil {
		lines = append(lines, pendingHelp(*p)...)
	}
	v.printLocked(lines...)
}

// resize follows the size of the user's terminal (SIGWINCH): the agent's
// terminal takes it while this client drives (the engine ignores the
// others).
func (v *attachView) resize() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.readSize()
	if v.terminal {
		_, _ = attachCall(v, koewire.RPCTerminalResize,
			&koewire.TerminalResizeParams{SessionID: v.session, Slot: agentSlot, Cols: v.cols, Rows: v.rows})
	}
}
