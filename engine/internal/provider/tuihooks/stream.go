// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// An agent's stream-json output, written while its terminal interface runs
// (its dual output): one JSON object per line, each with its "type". The
// stream opens with a system line of subtype "session_start" and ends,
// when the agent exits cleanly, with one of subtype "session_end". Every
// other line is the agent's (its messages, its requests and their
// outcomes), given raw to its provider.

// Stream lines the reader itself reads: the system lines that open and
// end the stream.
const (
	streamSystem       = "system"
	streamSessionStart = "session_start"
	streamSessionEnd   = "session_end"
)

// DefaultMaxStreamLine bounds a line of the stream when the reader is
// given no bound: a tool's result may carry a whole file.
const DefaultMaxStreamLine = 64 << 20

// ErrStreamLineTooLong is the error of a line over the reader's bound: it
// is skipped, and the stream goes on.
var ErrStreamLineTooLong = errors.New("tuihooks: a line of the stream is over its bound")

// ErrStreamLost is the end of a stream that ended without its
// session_end while the agent's process still ran.
var ErrStreamLost = errors.New("tuihooks: the agent's stream ended without its end")

// StreamLine is one line of the stream other than its start and its end:
// its type, subtype and session, and the line as it came.
type StreamLine struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// Raw is the whole line, without its newline.
	Raw json.RawMessage `json:"-"`
}

// StreamStart is what the stream's session_start says: the agent's
// conversation and folder, the version of the stream's protocol and of
// the agent, and the types of line it may write.
type StreamStart struct {
	SessionID       string   `json:"session_id"`
	Cwd             string   `json:"cwd"`
	ProtocolVersion int      `json:"protocol_version"`
	Version         string   `json:"version"`
	SupportedEvents []string `json:"supported_events"`
}

// StreamEnd is how a stream ended.
type StreamEnd int

const (
	// StreamEnded: the agent wrote its session_end.
	StreamEnded StreamEnd = iota
	// StreamExited: it ended without one, once the agent's process had
	// ended (Running false): the process's end tells why.
	StreamExited
	// StreamLost: it ended without one while the process still ran
	// (ErrStreamLost): the engine no longer follows the agent.
	StreamLost
)

func (e StreamEnd) String() string {
	switch e {
	case StreamEnded:
		return "ended"
	case StreamExited:
		return "exited"
	case StreamLost:
		return "lost"
	}
	return fmt.Sprintf("StreamEnd(%d)", int(e))
}

// StreamHandler is told what the stream gives, on the reader's goroutine,
// in the stream's order. A nil func is told nothing.
type StreamHandler struct {
	// Start is each session_start (one per process: a conversation the
	// agent restarts in place goes on in the same stream with none).
	Start func(StreamStart)
	// Line is every other line before the end.
	Line func(StreamLine)
	// Skipped is a line that was not read, and why: over the bound
	// (ErrStreamLineTooLong), not a JSON object, or with no type. The
	// stream goes on.
	Skipped func(error)
	// End is how the stream ended, once: at its session_end, or when the
	// reader found its end without one. err is ErrStreamLost for
	// StreamLost, joined with the read's error if it failed.
	End func(end StreamEnd, err error)
}

// StreamConfig is how a stream is read.
type StreamConfig struct {
	// MaxLine is the bound on a line, in bytes; 0 is
	// DefaultMaxStreamLine.
	MaxLine int
	// Running tells whether the agent's process still runs when the
	// stream ends without its session_end; nil: it does.
	Running func() bool
}

// ReadStream reads the stream r until its end, telling h what it gives.
// A line is bounded (StreamConfig.MaxLine): a longer one is skipped,
// never held whole. The end is told once (StreamHandler.End): at the
// session_end, after which the rest of r is read and dropped, or at the end
// of r, as StreamLost while the process runs and StreamExited once it
// ended. It returns when r ends.
func ReadStream(r io.Reader, cfg StreamConfig, h StreamHandler) {
	max := cfg.MaxLine
	if max <= 0 {
		max = DefaultMaxStreamLine
	}
	br := bufio.NewReaderSize(r, min(max, 64<<10))
	ended := false
	var line []byte
	over := false
	for {
		chunk, err := br.ReadSlice('\n')
		n := len(line) + len(chunk)
		if bytes.HasSuffix(chunk, []byte{'\n'}) {
			n-- // the newline is not the line's
		}
		if n > max {
			over, line = true, line[:0]
		} else if !over {
			line = append(line, chunk...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if over {
			if !ended && h.Skipped != nil {
				h.Skipped(ErrStreamLineTooLong)
			}
			over = false
		} else if len(line) > 0 && !ended {
			ended = readStreamLine(line, h)
		}
		line = line[:0]
		if err != nil {
			if ended {
				return
			}
			end, endErr := StreamLost, ErrStreamLost
			if cfg.Running != nil && !cfg.Running() {
				end, endErr = StreamExited, nil
			}
			if err != io.EOF {
				endErr = errors.Join(endErr, err)
			}
			if h.End != nil {
				h.End(end, endErr)
			}
			return
		}
	}
}

// readStreamLine reads one line and reports whether it was the stream's
// end.
func readStreamLine(raw []byte, h StreamHandler) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return false
	}
	var l StreamLine
	if err := json.Unmarshal(raw, &l); err != nil || l.Type == "" {
		if h.Skipped != nil {
			if err == nil {
				err = errors.New("no type")
			}
			h.Skipped(fmt.Errorf("tuihooks: a line of the stream is not read: %w", err))
		}
		return false
	}
	l.Raw = append(json.RawMessage(nil), raw...)
	if l.Type == streamSystem {
		switch l.Subtype {
		case streamSessionStart:
			var start struct {
				Data StreamStart `json:"data"`
			}
			if err := json.Unmarshal(raw, &start); err != nil {
				if h.Skipped != nil {
					h.Skipped(fmt.Errorf("tuihooks: the stream's start is not read: %w", err))
				}
				return false
			}
			if start.Data.SessionID == "" {
				start.Data.SessionID = l.SessionID
			}
			if h.Start != nil {
				h.Start(start.Data)
			}
			return false
		case streamSessionEnd:
			if h.End != nil {
				h.End(StreamEnded, nil)
			}
			return true
		}
	}
	if h.Line != nil {
		h.Line(l)
	}
	return false
}
