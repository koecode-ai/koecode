// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"strings"
	"sync"
)

// Limits of the plain-text copy of a process's output.
const (
	// OutputMaxLines is how many finished lines the copy keeps.
	OutputMaxLines = 2000
	// OutputMaxLineBytes is where a line is cut.
	OutputMaxLineBytes = 4000
)

// escState is where the output parser is inside an escape sequence.
type escState uint8

const (
	escNone         escState = iota
	escEscape                // got ESC
	escCSI                   // ESC [ … final byte
	escOSC                   // ESC ] … BEL or ESC \
	escOSCEscape             // ESC inside an OSC (maybe its terminator)
	escIntermediate          // ESC + intermediate bytes … final byte
)

// outputBuffer is the plain-text copy of a process's terminal output, for
// process.output (the agent's get_process_output): escape sequences are
// dropped and a carriage return overwrites the line, so a progress bar reads
// as its last state, what a person would see, not the raw bytes. It is safe
// for concurrent use: the terminal's output pump writes it
// (term.Spec.Observer) while process.output reads it.
type outputBuffer struct {
	maxLines, maxLineBytes int

	mu        sync.Mutex
	lines     []string
	current   []byte
	pendingCR bool
	esc       escState
}

func newOutputBuffer() *outputBuffer {
	return &outputBuffer{maxLines: OutputMaxLines, maxLineBytes: OutputMaxLineBytes}
}

// Write appends output. It never fails and never keeps data.
func (b *outputBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range data {
		b.consume(c)
	}
	return len(data), nil
}

// Tail is the last n lines, the one still being written included (none for
// n <= 0).
func (b *outputBuffer) Tail(n int) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	all := b.lines
	if len(b.current) > 0 {
		all = append(all[:len(all):len(all)], text(b.current))
	}
	n = max(0, min(n, len(all)))
	return append([]string{}, all[len(all)-n:]...)
}

func (b *outputBuffer) consume(c byte) {
	switch b.esc {
	case escEscape:
		switch {
		case c == '[':
			b.esc = escCSI
		case c == ']':
			b.esc = escOSC
		case c >= 0x20 && c <= 0x2F:
			b.esc = escIntermediate
		default: // a two-byte sequence
			b.esc = escNone
		}
		return
	case escCSI:
		if c >= 0x40 && c <= 0x7E {
			b.esc = escNone
		}
		return
	case escIntermediate:
		if c >= 0x30 && c <= 0x7E {
			b.esc = escNone
		}
		return
	case escOSC:
		if c == 0x07 {
			b.esc = escNone
		} else if c == 0x1B {
			b.esc = escOSCEscape
		}
		return
	case escOSCEscape:
		if c == '\\' {
			b.esc = escNone
		} else {
			b.esc = escOSC
		}
		return
	}

	switch {
	case c == 0x1B:
		b.esc = escEscape
	case c == '\n':
		b.finishLine()
	case c == '\r':
		b.pendingCR = true
	case c == 0x08:
		if len(b.current) > 0 {
			b.current = b.current[:len(b.current)-1]
		}
	case c == '\t':
		b.write(c)
	case c < 0x20 || c == 0x7F:
	default:
		b.write(c)
	}
}

func (b *outputBuffer) write(c byte) {
	if b.pendingCR {
		b.current = b.current[:0]
		b.pendingCR = false
	}
	if len(b.current) < b.maxLineBytes {
		b.current = append(b.current, c)
	}
}

func (b *outputBuffer) finishLine() {
	b.pendingCR = false
	b.lines = append(b.lines, text(b.current))
	b.current = b.current[:0]
	if over := len(b.lines) - b.maxLines; over > 0 {
		// The array behind is reallocated by append as the slice moves on.
		b.lines = b.lines[over:]
	}
}

// separate ends a run's output with a blank line before the next run's.
// A run that ended in the middle of a line (the ^C the terminal
// echoes has no newline on Linux, nor has a prompt) gets that line finished
// first, so the blank line is there too. A sequence left open is dropped.
func (b *outputBuffer) separate() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.esc = escNone
	if len(b.current) > 0 {
		b.finishLine()
	}
	b.finishLine()
}

// text is a line as a string, with what is not UTF-8 (a character cut at
// OutputMaxLineBytes) replaced as Swift's String(decoding:as:) does.
func text(line []byte) string { return strings.ToValidUTF8(string(line), "\uFFFD") }
