// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"unicode/utf8"
)

// RawTail is how much of the latest raw output a terminal keeps for
// Scrollback, where the engine searches text the process wrote (the CLI's
// dialogs read the last 8 KiB). The dump a viewer gets comes from the
// emulator (screen.go), not from these bytes.
const RawTail = 64 << 10

// snapshotTrimWindow bounds the search for a line start when a snapshot
// begins in the middle of the output.
const snapshotTrimWindow = 64 << 10

// Ring is a circular byte buffer holding the last Cap bytes written. It is
// not safe for concurrent use; Terminal guards it with its own lock.
type Ring struct {
	max   int
	buf   []byte // grows up to max, then wraps
	head  int    // index of the oldest byte once len(buf) == max
	total uint64 // bytes ever written
}

// NewRing returns a ring that keeps the last capacity bytes (RawTail when
// capacity <= 0).
func NewRing(capacity int) *Ring {
	if capacity <= 0 {
		capacity = RawTail
	}
	return &Ring{max: capacity}
}

// Cap is the most the ring keeps.
func (r *Ring) Cap() int { return r.max }

// Len is how many bytes the ring holds now.
func (r *Ring) Len() int { return len(r.buf) }

// Total is how many bytes were ever written, including the ones overwritten.
func (r *Ring) Total() uint64 { return r.total }

// Write appends p, overwriting the oldest bytes once the ring is full.
func (r *Ring) Write(p []byte) {
	r.total += uint64(len(p))
	if len(p) >= r.max {
		r.buf = append(r.buf[:0], p[len(p)-r.max:]...)
		r.head = 0
		return
	}
	if room := r.max - len(r.buf); room > 0 {
		if len(p) <= room {
			r.buf = append(r.buf, p...)
			return
		}
		r.buf = append(r.buf, p[:room]...)
		p = p[room:]
		r.head = 0
	}
	for len(p) > 0 {
		n := copy(r.buf[r.head:], p)
		p = p[n:]
		r.head = (r.head + n) % r.max
	}
}

// Bytes returns a copy of the bytes held, oldest first.
func (r *Ring) Bytes() []byte {
	out := make([]byte, 0, len(r.buf))
	if len(r.buf) < r.max {
		return append(out, r.buf...)
	}
	out = append(out, r.buf[r.head:]...)
	return append(out, r.buf[:r.head]...)
}

// Snapshot is the bytes held, from a clean start. When older output was
// overwritten the first bytes are a cut in the middle of a line, an escape
// sequence or a UTF-8 character; the snapshot then starts at the next line
// (searched in the first 64 KiB), or at least at a character boundary.
func (r *Ring) Snapshot() []byte {
	out := r.Bytes()
	if r.total <= uint64(len(out)) {
		return out
	}
	window := out
	if len(window) > snapshotTrimWindow {
		window = window[:snapshotTrimWindow]
	}
	if i := bytes.IndexByte(window, '\n'); i >= 0 {
		return out[i+1:]
	}
	i := 0
	for i < len(out) && i < utf8.UTFMax && !utf8.RuneStart(out[i]) {
		i++
	}
	return out[i:]
}
