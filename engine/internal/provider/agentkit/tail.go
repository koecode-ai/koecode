// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"bytes"
	"strings"
	"sync"
)

// TailSize is how much of a server's output a failed start reports.
const TailSize = 4 << 10

// Tail keeps the end of what a server writes (TailSize), for the error of
// a failed start or of a server that ended. It is an io.Writer safe for
// concurrent use.
type Tail struct {
	mu  sync.Mutex
	buf []byte
}

// Write keeps b; the oldest output goes once there is four times TailSize.
func (t *Tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > 4*TailSize {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-TailSize:]...)
	}
	return len(b), nil
}

// Bytes is a copy of what is kept (up to four times TailSize).
func (t *Tail) Bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf...)
}

// String is the last TailSize bytes, valid UTF-8, trimmed.
func (t *Tail) String() string { return t.Last(TailSize) }

// Last is the last n bytes kept (at most TailSize), valid UTF-8, trimmed.
func (t *Tail) Last(n int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	n = min(n, TailSize)
	b := t.buf
	if len(b) > n {
		b = b[len(b)-n:]
	}
	return strings.TrimSpace(string(bytes.ToValidUTF8(b, nil)))
}
