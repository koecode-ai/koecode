// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// recordingsDir holds the recordings of an agent's stream-json output:
// Qwen Code 0.29.9's dual output, as its terminal interface wrote it
// (internal/testutil/fakeqwen/recordings).
const recordingsDir = "../../testutil/fakeqwen/recordings"

// recordedLines are the data of the recording's lines of kind, those of
// its first launch, as recorded (placeholders and all).
func recordedLines(t *testing.T, name, kind string) []json.RawMessage {
	t.Helper()
	f, err := os.Open(filepath.Join(recordingsDir, name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []json.RawMessage
	launches := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var l struct {
			Kind string          `json:"kind"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		if l.Kind == "launch" {
			if launches++; launches > 1 {
				break
			}
		}
		if l.Kind == kind {
			out = append(out, l.Data)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatalf("%s: no %s lines", name, kind)
	}
	return out
}

// joinLines is lines as a stream: one per line.
func joinLines(lines []json.RawMessage) []byte {
	var b bytes.Buffer
	for _, l := range lines {
		b.Write(l)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// streamGot is what a reader told its handler.
type streamGot struct {
	starts  []StreamStart
	lines   []StreamLine
	skipped []error
	ends    []StreamEnd
	errs    []error
}

func (g *streamGot) handler() StreamHandler {
	return StreamHandler{
		Start:   func(s StreamStart) { g.starts = append(g.starts, s) },
		Line:    func(l StreamLine) { g.lines = append(g.lines, l) },
		Skipped: func(err error) { g.skipped = append(g.skipped, err) },
		End:     func(e StreamEnd, err error) { g.ends, g.errs = append(g.ends, e), append(g.errs, err) },
	}
}

func readAll(data []byte, cfg StreamConfig) *streamGot {
	g := &streamGot{}
	ReadStream(bytes.NewReader(data), cfg, g.handler())
	return g
}

// The recorded streams read whole: one session_start, with the protocol's
// version, the agent's and the types of line it may write; every line
// between it and the session_end given raw, in order; the end told once,
// as ended. After /clear the stream goes on under the new conversation
// with no new start; a request and its outcome are lines like any other.
func TestReadStreamRecorded(t *testing.T) {
	for _, name := range []string{"text", "clear", "cancel", "mcp"} {
		t.Run(name, func(t *testing.T) {
			recorded := recordedLines(t, name, "stream")
			g := readAll(joinLines(recorded), StreamConfig{})
			if len(g.starts) != 1 {
				t.Fatalf("starts = %+v", g.starts)
			}
			s := g.starts[0]
			if s.SessionID != "{{session}}" || s.Cwd != "{{dir}}" || s.ProtocolVersion != 2 || s.Version != "0.29.9" ||
				!slices.Contains(s.SupportedEvents, "control_request") {
				t.Errorf("start = %+v", s)
			}
			if !slices.Equal(g.ends, []StreamEnd{StreamEnded}) || g.errs[0] != nil || len(g.skipped) != 0 {
				t.Fatalf("ends %v %v, skipped %v", g.ends, g.errs, g.skipped)
			}
			// Every line but the first (the start) and the last (the end).
			between := recorded[1 : len(recorded)-1]
			if len(g.lines) != len(between) {
				t.Fatalf("%d lines, recorded %d", len(g.lines), len(between))
			}
			sessions := map[string]bool{}
			for i, l := range g.lines {
				if !bytes.Equal(l.Raw, between[i]) {
					t.Fatalf("line %d = %s, recorded %s", i, l.Raw, between[i])
				}
				var want StreamLine
				_ = json.Unmarshal(between[i], &want)
				if l.Type != want.Type || l.Subtype != want.Subtype || l.SessionID != want.SessionID {
					t.Errorf("line %d read as %+v", i, l)
				}
				if l.SessionID != "" {
					sessions[l.SessionID] = true
				}
			}
			types := map[string]bool{}
			for _, l := range g.lines {
				types[l.Type] = true
			}
			switch name {
			case "clear":
				if len(sessions) != 2 {
					t.Errorf("after /clear the lines name %v, want the old and the new conversation", sessions)
				}
			case "mcp":
				if !types["control_request"] || !types["control_response"] {
					t.Errorf("types %v: the request and its outcome are not given", types)
				}
			case "cancel", "text":
				if !types["user"] || !types["assistant"] || !types["stream_event"] {
					t.Errorf("types %v", types)
				}
			}
		})
	}
}

// A stream that ends without its session_end is lost while the agent's
// process runs, and only exited once it ended; a failed read is lost too,
// with its error. The lines before the end are all given.
func TestReadStreamLost(t *testing.T) {
	recorded := recordedLines(t, "text", "stream")
	cut := joinLines(recorded[:len(recorded)-1])
	running := true
	cfg := StreamConfig{Running: func() bool { return running }}

	g := readAll(cut, cfg)
	if !slices.Equal(g.ends, []StreamEnd{StreamLost}) || !errors.Is(g.errs[0], ErrStreamLost) {
		t.Fatalf("running: ends %v %v, want lost", g.ends, g.errs)
	}
	if len(g.starts) != 1 || len(g.lines) != len(recorded)-2 {
		t.Errorf("%d starts, %d lines", len(g.starts), len(g.lines))
	}
	if g := readAll(cut, StreamConfig{}); !slices.Equal(g.ends, []StreamEnd{StreamLost}) {
		t.Errorf("no Running: ends %v, want lost", g.ends)
	}

	running = false
	if g := readAll(cut, cfg); !slices.Equal(g.ends, []StreamEnd{StreamExited}) || g.errs[0] != nil {
		t.Errorf("exited: ends %v %v", g.ends, g.errs)
	}

	broken := errors.New("broken")
	running = true
	g = &streamGot{}
	ReadStream(io.MultiReader(bytes.NewReader(cut), errReader{broken}), cfg, g.handler())
	if !slices.Equal(g.ends, []StreamEnd{StreamLost}) || !errors.Is(g.errs[0], ErrStreamLost) || !errors.Is(g.errs[0], broken) {
		t.Errorf("failed read: ends %v %v", g.ends, g.errs)
	}

	// An empty stream (the agent never wrote) is lost the same way.
	if g := readAll(nil, StreamConfig{}); !slices.Equal(g.ends, []StreamEnd{StreamLost}) || len(g.starts) != 0 {
		t.Errorf("empty: %+v", g)
	}
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

// A line is bounded: one over the bound is skipped and told, never held
// whole, and the stream goes on; one at the bound is read. A line that is
// not a JSON object with a type is skipped the same way.
func TestReadStreamBound(t *testing.T) {
	recorded := recordedLines(t, "mcp", "stream")
	longest := 0
	for _, l := range recorded {
		longest = max(longest, len(l))
	}
	over := `{"type":"assistant","text":"` + strings.Repeat("x", longest) + `"}`
	lines := slices.Concat(recorded[:3], []json.RawMessage{json.RawMessage(over), json.RawMessage("not json"), json.RawMessage(`{"no":"type"}`)}, recorded[3:])
	g := readAll(joinLines(lines), StreamConfig{MaxLine: longest})
	if len(g.skipped) != 3 || !errors.Is(g.skipped[0], ErrStreamLineTooLong) || errors.Is(g.skipped[1], ErrStreamLineTooLong) {
		t.Fatalf("skipped %v", g.skipped)
	}
	if len(g.lines) != len(recorded)-2 || len(g.starts) != 1 || !slices.Equal(g.ends, []StreamEnd{StreamEnded}) {
		t.Fatalf("%d lines (recorded %d), starts %d, ends %v", len(g.lines), len(recorded)-2, len(g.starts), g.ends)
	}
	// A whole stream over the bound, cut anywhere, still ends.
	if g := readAll([]byte(over), StreamConfig{MaxLine: 16}); len(g.skipped) != 1 || !slices.Equal(g.ends, []StreamEnd{StreamLost}) {
		t.Errorf("one long line with no newline: %+v", g)
	}
}

// What comes after the session_end is not given, and the end is told
// once.
func TestReadStreamAfterEnd(t *testing.T) {
	recorded := recordedLines(t, "text", "stream")
	g := readAll(joinLines(append(slices.Clone(recorded), recorded[1], recorded[len(recorded)-1])), StreamConfig{})
	if len(g.lines) != len(recorded)-2 || !slices.Equal(g.ends, []StreamEnd{StreamEnded}) {
		t.Errorf("%d lines, ends %v", len(g.lines), g.ends)
	}
}
