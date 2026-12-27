// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// readPipe reads p on a goroutine; the result comes once the stream ended.
func readPipe(p *StreamPipe, cfg StreamConfig) <-chan *streamGot {
	out := make(chan *streamGot, 1)
	go func() {
		g := &streamGot{}
		ReadStream(p, cfg, g.handler())
		out <- g
	}()
	return out
}

func waitStream(t *testing.T, ch <-chan *streamGot) *streamGot {
	t.Helper()
	select {
	case g := <-ch:
		return g
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end")
		return nil
	}
}

// The stream's pipe is the engine's (checkStreamFile), which the agent can
// open for writing at once. A reader started before the agent opened it
// waits for it; the agent's lines come whole, in pieces or not, and the
// agent closing its end after its session_end ends the stream; without a
// session_end, while it runs, the stream is lost.
func TestStreamPipe(t *testing.T) {
	lines := recordedLines(t, "text", "stream")
	for _, c := range []struct {
		name string
		data []byte
		want StreamEnd
	}{
		{"whole", joinLines(lines), StreamEnded},
		{"lost", joinLines(lines[:len(lines)-1]), StreamLost},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.jsonl")
			p, err := OpenStreamPipe(path)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			checkStreamFile(t, p.Path(), path)
			got := readPipe(p, StreamConfig{})
			w := openAsAgent(t, p.Path())
			half := len(c.data) / 2
			for _, part := range [][]byte{c.data[:half], c.data[half:]} {
				if _, err := w.Write(part); err != nil {
					t.Fatal(err)
				}
			}
			_ = w.Close()
			g := waitStream(t, got)
			if len(g.starts) != 1 || len(g.lines) == 0 || !slices.Equal(g.ends, []StreamEnd{c.want}) {
				t.Fatalf("%d starts, %d lines, ends %v", len(g.starts), len(g.lines), g.ends)
			}
		})
	}
}

// Closing the pipe ends the reading of an agent that never opened it, and
// a pipe already there is refused.
func TestStreamPipeClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	p, err := OpenStreamPipe(path)
	if err != nil {
		t.Fatal(err)
	}
	got := readPipe(p, StreamConfig{Running: func() bool { return false }})
	if _, err := OpenStreamPipe(path); err == nil {
		t.Error("a pipe already there was made again")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if g := waitStream(t, got); !slices.Equal(g.ends, []StreamEnd{StreamExited}) || len(g.starts) != 0 {
		t.Errorf("closed: %+v", g)
	}
}
