// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fakekit

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
)

// What the fakes of a terminal agent (fakeclaude, fakeqwen) share when they
// replay a recording of the real CLI: the pace between the channels the
// engine follows on its own, the CLI's reports to its terminal, its hooks
// posted, its terminal in raw mode and the keys read from it.

// Pace is the duration the environment variable env holds (Go's syntax),
// how long a replay waits after a line the engine follows on its own; 0
// when it is unset. A value that is no duration exits 2.
func Pace(env string) time.Duration {
	v := os.Getenv(env)
	if v == "" {
		return 0
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		Exit(2, env+":", err)
	}
	return d
}

// Report writes an OSC 7501 report carrying s to the terminal (stdout), as
// the CLIs report their state.
func Report(s string) {
	os.Stdout.WriteString("\x1b]7501;" + s + "\x1b\\")
}

// PostHook posts data, a hook's body, to url as an HTTP hook of the CLIs
// does, and returns the answer's status and body.
func PostHook(url string, data []byte) (status int, answer []byte, err error) {
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	answer, err = io.ReadAll(resp.Body)
	return resp.StatusCode, answer, err
}

// MakeRaw puts the terminal at fd in raw mode, as a CLI's interface does
// (the engine may wait for it before typing), and returns the restore
// function, which runs once. Nothing when fd is no terminal.
func MakeRaw(fd int) (restore func()) {
	r, err := platform.MakeRaw(fd)
	if err != nil {
		return func() {}
	}
	var once sync.Once
	return func() { once.Do(func() { _ = r() }) }
}

// SkipOSC reads an OSC sequence after its ESC, up to its ST (ESC \) or
// BEL: the terminal's answer to a probe is no key.
func SkipOSC(r *bufio.Reader) {
	var prev byte
	for {
		b, err := r.ReadByte()
		if err != nil || b == 0x07 || (prev == 0x1b && b == '\\') {
			return
		}
		prev = b
	}
}

// IsOSC reports whether the byte b just read from r, before the bytes r
// holds, starts an OSC sequence (ESC ]).
func IsOSC(b byte, r *bufio.Reader) bool {
	if b != 0x1b || r.Buffered() == 0 {
		return false
	}
	next, err := r.Peek(1)
	return err == nil && next[0] == ']'
}
