// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"koecode.ai/engine/internal/testutil/fakekit"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/fakeqwen/script"
)

// A replay in the terminal plays the part of the recording one start of the
// CLI played (a segment: a --session-id start, or a --resume one), in its
// order: the reports, hooks and dual output lines go out as recorded, with
// this run's values in the placeholders; each line the recorder appended
// to the input file is waited for in the file and must be the same (the
// engine's), and each key it typed in the terminal is waited for on the
// PTY. A line the engine never writes fails the replay once the fake is
// stopped or its terminal closes.
//
// The recorder's /quit is the replay's rest: what the engine does not do.
// There the fake logs "replay done" and waits; once it is stopped (a
// signal, the terminal closed, or /quit typed), it plays the rest of the
// segment (SessionEnd, session_end) and exits with the recorded code.
//
// The input file is read as the CLI reads it: polled, from where the last
// read ended, whole lines only. An answer to a request the replay already
// resolved (control_response) gets the CLI's error at once, whenever it
// comes; the recording's late answer (permission_late) is therefore not
// waited for.

// lateError is the CLI's control_response to an answer of a request it
// has no longer (Qwen Code 0.29.9).
const lateError = "unknown request_id (already resolved, cancelled, or never issued)"

// defaultInputPoll is how often Qwen Code looks at its input file.
const defaultInputPoll = 500 * time.Millisecond

// segment is the lines one start of the CLI played: its launch, then up
// to its exit.
type segment struct {
	launch recordings.Line
	lines  []recordings.Line
}

// segments splits rec at each launch.
func segments(rec *recordings.Recording) []segment {
	var out []segment
	for _, l := range rec.Lines {
		if l.Kind == recordings.KindLaunch {
			out = append(out, segment{launch: l})
			continue
		}
		if len(out) > 0 {
			out[len(out)-1].lines = append(out[len(out)-1].lines, l)
		}
	}
	return out
}

// pick is the first segment of transport whose start is a resume when
// resume is (a TUI's), nil when there is none.
func pick(segs []segment, transport string, resume bool) *segment {
	for i, s := range segs {
		if s.launch.Transport != transport {
			continue
		}
		if transport == recordings.TransportTUI && slices.Contains(s.launch.Args, "--resume") != resume {
			continue
		}
		return &segs[i]
	}
	return nil
}

// askedTools are the tools the segment's control_requests ask for.
func (s *segment) askedTools() []string {
	var out []string
	for _, l := range s.lines {
		if l.Kind != recordings.KindStream {
			continue
		}
		var m struct {
			Type    string `json:"type"`
			Request struct {
				ToolName string `json:"tool_name"`
			} `json:"request"`
		}
		if json.Unmarshal(l.Data, &m) == nil && m.Type == "control_request" && m.Request.ToolName != "" {
			out = append(out, m.Request.ToolName)
		}
	}
	return out
}

// checkLaunch says how l differs from the segment's launch in what the
// replay depends on: the start (new or resumed), the files, the approval
// mode, the koecode MCP server, the tools excluded and allowed (the
// engine's launch may add some, never one the recording asks for). The
// prompt and the model the engine adds change nothing the recording
// holds.
func (s *segment) checkLaunch(l launch) error {
	rl, err := parseArgs(s.launch.Args)
	if err != nil {
		return err
	}
	var diffs []string
	if rl.resume != l.resume {
		diffs = append(diffs, fmt.Sprintf("resume %v, recorded %v", l.resume, rl.resume))
	}
	if l.session == "" {
		diffs = append(diffs, "no --session-id nor --resume")
	}
	if l.jsonFile == "" || l.inputFile == "" {
		diffs = append(diffs, "no --json-file or --input-file")
	}
	if l.approval != rl.approval {
		diffs = append(diffs, fmt.Sprintf("--approval-mode %q, recorded %q", l.approval, rl.approval))
	}
	if rl.mcpConfig != "" && !slices.Contains(mcpServers(l.mcpConfig), "koecode") {
		diffs = append(diffs, "no koecode MCP server")
	}
	for _, t := range rl.excluded {
		if !slices.Contains(l.excluded, t) {
			diffs = append(diffs, "tool "+t+" not excluded")
		}
	}
	for _, t := range rl.allowed {
		if !slices.Contains(l.allowed, t) {
			diffs = append(diffs, "tool "+t+" not allowed")
		}
	}
	for _, t := range s.askedTools() {
		if slices.Contains(l.allowed, t) {
			diffs = append(diffs, "tool "+t+" allowed, which the recording asks for")
		}
		if slices.Contains(l.excluded, t) {
			diffs = append(diffs, "tool "+t+" excluded, which the recording asks for")
		}
	}
	if len(diffs) > 0 {
		return errors.New(strings.Join(diffs, "; "))
	}
	return nil
}

// tui is a replay in the terminal.
type tui struct {
	name  string
	log   *logger
	hooks hooks
	v     values
	// noReports leaves the OSC reports out ($FAKEQWEN_NO_REPORTS).
	noReports bool

	streamMu sync.Mutex
	stream   *os.File
	// resolved are the requests a control_response closed (under
	// streamMu).
	resolved map[string]bool

	inputs chan json.RawMessage
	keys   chan byte
	// closed closes with keys, when the terminal closed.
	closed chan struct{}
	sig    chan os.Signal
}

func replayTUI(rec *recordings.Recording, l launch, log *logger) int {
	name := rec.Meta.Name
	seg := pick(segments(rec), recordings.TransportTUI, l.resume)
	if seg == nil {
		fakekit.Exit(errSetup, "fakeqwen: recording", name, "has no start of the terminal with resume", l.resume)
	}
	if err := seg.checkLaunch(l); err != nil {
		fakekit.Exit(errSetup, "fakeqwen: the launch differs from recording "+name+":", err)
	}
	h, err := readHooks()
	if err != nil {
		fakekit.Exit(errSetup, "fakeqwen: system defaults:", err)
	}
	cwd, _ := os.Getwd()
	t := &tui{
		name: name, log: log, hooks: h,
		v:         newValues(l.session, cwd, filepath.Dir(l.jsonFile), h.url(), mcpCommand(l.mcpConfig)),
		resolved:  map[string]bool{},
		noReports: os.Getenv(script.EnvNoReports) == "1",
		inputs:    make(chan json.RawMessage, 64),
		keys:      make(chan byte, 1<<16),
		closed:    make(chan struct{}),
		sig:       make(chan os.Signal, 1),
	}
	start := "--session-id"
	if l.resume {
		start = "--resume"
	}
	log.printf("replay %s %s %s pid %d", name, start, l.session, os.Getpid())
	if t.stream, err = openStream(l.jsonFile); err != nil {
		fakekit.Exit(errSetup, "fakeqwen: --json-file:", err)
	}
	restore := fakekit.MakeRaw(int(os.Stdin.Fd()))
	defer restore()
	signal.Notify(t.sig, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	go t.readKeys()
	go t.readInput(l.inputFile, inputPoll())
	return t.play(seg.lines)
}

// mcpCommand is the command of the koecode server of an --mcp-config.
func mcpCommand(config string) string {
	var c struct {
		MCPServers map[string]struct {
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	_ = json.Unmarshal([]byte(config), &c)
	return c.MCPServers["koecode"].Command
}

// inputPoll is the poll of the input file ($FAKEQWEN_INPUT_POLL).
func inputPoll() time.Duration {
	if d := fakekit.Pace(script.EnvInputPoll); d > 0 {
		return d
	}
	return defaultInputPoll
}

// play replays lines and returns the exit code.
func (t *tui) play(lines []recordings.Line) int {
	skip := lateLines(lines)
	pace, last := fakekit.Pace(script.EnvReplayPace), ""
	for i, l := range lines {
		if skip[i] {
			continue
		}
		if l.Kind == recordings.KindKeys && l.Action == recordings.ActionCommand {
			return t.rest(lines[i:], skip[i:])
		}
		if !t.emits(l) {
			continue
		}
		if pace > 0 && paced(last) && last != l.Kind {
			time.Sleep(pace)
		}
		last = l.Kind
		if code, done := t.line(i, l); done {
			return code
		}
	}
	return t.rest(nil, nil)
}

// emits reports whether the replay plays l: the screens and the requests
// to the model are a reference; the reports are left out with
// $FAKEQWEN_NO_REPORTS.
func (t *tui) emits(l recordings.Line) bool {
	if l.Kind == recordings.KindReport && t.noReports {
		return false
	}
	return l.Kind != recordings.KindScreen && l.Kind != recordings.KindModel
}

// paced reports whether a line of kind is one the engine follows on its
// own, which the replay waits after ($FAKEQWEN_REPLAY_PACE): a hook waits
// for the engine's answer, an input or a key for the engine.
func paced(kind string) bool {
	return kind == recordings.KindStream || kind == recordings.KindReport
}

// line plays l, the line i of the segment; done when the fake must end,
// with its code.
func (t *tui) line(i int, l recordings.Line) (code int, done bool) {
	switch l.Kind {
	case recordings.KindReport:
		fakekit.Report(string(t.v.expand([]byte(l.Report))))
	case recordings.KindHook:
		t.hooks.fire(t.log, l.Hook, t.v.expand(l.Body))
	case recordings.KindStream:
		t.writeStream(t.v.expand(l.Data))
	case recordings.KindInput:
		return t.awaitInput(i, l)
	case recordings.KindKeys:
		return t.awaitKeys(i, l)
	case recordings.KindExit:
		return *l.Code, true
	}
	return 0, false
}

// awaitInput waits for the engine's next line of the input file, which
// must be l's, until the fake is stopped (a signal, the terminal closed).
func (t *tui) awaitInput(i int, l recordings.Line) (int, bool) {
	want := t.v.expand(l.Data)
	select {
	case got := <-t.inputs:
		if !sameJSON(got, want) {
			return t.fail("input line %d is %s, the recording's %s", i, got, want), true
		}
		return 0, false
	case s := <-t.sig:
		return t.fail("%v while the input line %d (%s) had not come", s, i, want), true
	case <-t.closed:
		return t.fail("the terminal closed while the input line %d (%s) had not come", i, want), true
	}
}

// awaitKeys waits for the keys typed at l, which must be l's.
func (t *tui) awaitKeys(i int, l recordings.Line) (int, bool) {
	var got []byte
	for len(got) < len(l.Keys) {
		select {
		case b, ok := <-t.keys:
			if !ok {
				return t.fail("the terminal closed while the keys of line %d (%q) had not come", i, l.Keys), true
			}
			got = append(got, b)
		case s := <-t.sig:
			return t.fail("%v while the keys of line %d (%q) had not come", s, i, l.Keys), true
		}
	}
	t.log.printf("keys %s %q", l.Action, got)
	if string(got) != l.Keys {
		return t.fail("keys %q typed at line %d, the recording's %q", got, i, l.Keys), true
	}
	return 0, false
}

// rest is the replay at its rest: lines is the segment from the
// recorder's first command on. It waits until the fake is stopped (a
// signal, the terminal closed, the commands typed), then plays what the
// CLI did once stopped, and returns the recorded exit code.
func (t *tui) rest(lines []recordings.Line, skip []bool) int {
	t.log.printf("replay done")
	if os.Getenv(script.EnvDropStream) == "1" {
		t.streamMu.Lock()
		_ = t.stream.Close()
		t.stream = nil
		t.streamMu.Unlock()
		t.log.printf("dual output dropped")
	}
	var commands []byte
	for _, l := range lines {
		if l.Kind == recordings.KindKeys && l.Action == recordings.ActionCommand {
			commands = append(commands, l.Keys...)
		}
	}
	var typed []byte
wait:
	for {
		select {
		case b, ok := <-t.keys:
			if !ok {
				t.log.printf("terminal closed")
				break wait
			}
			typed = append(typed, b)
			if len(commands) > 0 && bytes.Equal(typed, commands) {
				t.log.printf("keys command %q", typed)
				break wait
			}
			if !bytes.HasPrefix(commands, typed) {
				t.log.printf("keys after the recording %q", typed)
				typed = nil
			}
		case in := <-t.inputs:
			t.log.printf("input after the recording %s", in)
		case s := <-t.sig:
			t.log.printf("signal %v", s)
			break wait
		}
	}
	for i, l := range lines {
		if skip[i] || l.Kind == recordings.KindKeys || !t.emits(l) {
			continue
		}
		if code, done := t.line(i, l); done {
			return code
		}
	}
	return 0
}

// fail says, on stderr and in the log, why the replay cannot go on, and
// returns errReplay.
func (t *tui) fail(format string, args ...any) int {
	msg := "replay of " + t.name + ": " + fmt.Sprintf(format, args...)
	t.log.printf("%s", msg)
	fmt.Fprintln(os.Stderr, "fakeqwen:", msg)
	return errReplay
}

// writeStream appends a line to the dual output and notes a request it
// resolves; nothing once the dual output was dropped.
func (t *tui) writeStream(data []byte) {
	t.streamMu.Lock()
	defer t.streamMu.Unlock()
	if t.stream == nil {
		return
	}
	if id, ok := controlResponse(data); ok {
		t.resolved[id] = true
	}
	if _, err := t.stream.Write(append(bytes.TrimSpace(data), '\n')); err != nil {
		t.log.printf("dual output: %v", err)
	}
}

// controlResponse is the request a dual output line's control_response
// answers.
func controlResponse(data []byte) (string, bool) {
	var m struct {
		Type     string `json:"type"`
		Response struct {
			RequestID string `json:"request_id"`
		} `json:"response"`
	}
	if json.Unmarshal(data, &m) != nil || m.Type != "control_response" {
		return "", false
	}
	return m.Response.RequestID, true
}

// inputLine is a command of the input file.
type inputLine struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id"`
}

// lateLines are the lines of a segment the replay does not wait for nor
// play: each answer the recorder wrote to a request already resolved, and
// the CLI's error to it, which the fake gives at once if such an answer
// comes (readInput).
func lateLines(lines []recordings.Line) []bool {
	skip := make([]bool, len(lines))
	resolved, late := map[string]bool{}, map[string]bool{}
	for i, l := range lines {
		switch l.Kind {
		case recordings.KindStream:
			id, ok := controlResponse(l.Data)
			if !ok {
				continue
			}
			if late[id] {
				skip[i], late[id] = true, false
				continue
			}
			resolved[id] = true
		case recordings.KindInput:
			var in inputLine
			if json.Unmarshal(l.Data, &in) == nil && in.RequestID != "" && resolved[in.RequestID] {
				skip[i], late[in.RequestID] = true, true
			}
		}
	}
	return skip
}

// readInput polls the input file at path every poll, as the CLI does,
// and reads its new whole lines: an answer to a resolved request gets the
// CLI's error on the dual output, the others go to t.inputs.
func (t *tui) readInput(path string, poll time.Duration) {
	var (
		off     int64
		partial []byte
	)
	for {
		b, err := readFrom(path, off)
		switch {
		case errors.Is(err, errTruncated):
			t.log.printf("input file truncated")
			off, partial = 0, nil
		case err != nil && !errors.Is(err, os.ErrNotExist):
			t.log.printf("input file: %v", err)
		}
		off += int64(len(b))
		partial = append(partial, b...)
		for {
			n := bytes.IndexByte(partial, '\n')
			if n < 0 {
				break
			}
			line := bytes.TrimSpace(partial[:n])
			partial = partial[n+1:]
			if len(line) > 0 {
				t.input(line)
			}
		}
		time.Sleep(poll)
	}
}

// input takes one line of the input file.
func (t *tui) input(line []byte) {
	var in inputLine
	if json.Unmarshal(line, &in) != nil {
		t.log.printf("input not JSON %q", line)
		return
	}
	t.log.printf("input %s", in.Type)
	if in.RequestID != "" {
		t.streamMu.Lock()
		late := t.resolved[in.RequestID]
		t.streamMu.Unlock()
		if late {
			t.log.printf("late answer %s", in.RequestID)
			b, _ := json.Marshal(map[string]any{"type": "control_response", "response": map[string]any{
				"subtype": "error", "request_id": in.RequestID, "error": lateError}})
			t.writeStream(b)
			return
		}
	}
	t.inputs <- json.RawMessage(slices.Clone(line))
}

// errTruncated is an input file shorter than what was read of it.
var errTruncated = errors.New("truncated")

// readFrom reads the file at path from off to its end.
func readFrom(path string, off int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < off {
		return nil, errTruncated
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// readKeys feeds the bytes typed into the PTY to t.keys, but the
// terminal's answers to a probe; it closes t.keys when the PTY ends.
func (t *tui) readKeys() {
	r := bufio.NewReader(os.Stdin)
	for {
		b, err := r.ReadByte()
		if err != nil {
			close(t.keys)
			close(t.closed)
			return
		}
		if fakekit.IsOSC(b, r) {
			fakekit.SkipOSC(r)
			continue
		}
		t.keys <- b
	}
}

// sameJSON reports whether a and b hold the same JSON value.
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
