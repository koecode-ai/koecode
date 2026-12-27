// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package jsonrpc

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log/slog"
	"strings"
)

// maxLogLine is the longest stderr line logged whole.
const maxLogLine = 4 << 10

// LogLines logs every line of r (a server's stderr, kept out of the
// JSON-RPC channel) at debug level with msg, until r ends; a longer line
// is cut. mask, when not nil, masks secrets in each line before it is
// logged (a secret cut at the line's limit may show its first part). It
// returns when r ends.
func LogLines(r io.Reader, log *slog.Logger, msg string, mask *strings.Replacer) {
	LogLinesTo(r, log, msg, mask, nil)
}

// LogLinesTo is LogLines that also hands each complete line, unmasked and
// without its line end, to line when it is not nil (a server's listening
// line, agentkit.ServerOptions.Listening), before it is logged. A line
// LogLines cuts is never handed: it is not the line that was written.
func LogLinesTo(r io.Reader, log *slog.Logger, msg string, mask *strings.Replacer, line func(string)) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	br := bufio.NewReaderSize(r, maxLogLine)
	for {
		b, err := br.ReadSlice('\n')
		cut := errors.Is(err, bufio.ErrBufferFull)
		if text := bytes.TrimRight(b, "\r\n"); len(text) > 0 {
			out := string(text)
			if line != nil && !cut {
				line(out)
			}
			if mask != nil {
				out = mask.Replace(out)
			}
			if cut {
				log.Debug(msg, "line", out, "cut", true)
			} else {
				log.Debug(msg, "line", out)
			}
		}
		for errors.Is(err, bufio.ErrBufferFull) {
			_, err = br.ReadSlice('\n')
		}
		if err != nil {
			return
		}
	}
}
