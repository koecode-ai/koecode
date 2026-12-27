// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/testutil/termtest"
)

// The unit rig: a session opened by the provider as the engine opens it
// (its hook route on a hook server, its system defaults file, its input
// file and dual output's FIFO in its folder), attached to a fake terminal
// that records what is written to it, and driven with the lines of B0's
// recordings, one by one, on the test's goroutine: each hook the engine
// installs (HookEvents) as the route hands it (OnHook), each dual output
// line as the core's reader hands it (ReadStream to the extension), each
// OSC report as the terminal gives it (OnProgramStatus), and, in their
// place, what the engine did: its input lines (SendPrompt,
// AnswerPermission) and its Ctrl+C (Cancel). What the person did in the
// terminal (keys of an answer, /quit) is the recording's other lines.

// fastTyping presses keys with short pauses.
func fastTyping() tuihooks.Typing {
	return tuihooks.Typing{PieceBytes: 128, Interval: 2 * time.Millisecond, SubmitDelay: 30 * time.Millisecond,
		RawModeWait: 2 * time.Second, RawModePoll: 5 * time.Millisecond, ConfirmDelay: 20 * time.Millisecond,
		ClearGap: 10 * time.Millisecond, EscapeGap: 30 * time.Millisecond}
}

type rig struct {
	t   *testing.T
	s   *session
	pty *termtest.FakePTY
	evs <-chan []provider.Event
	// refs are the calls of the requests the dual output opened, by the
	// request's id.
	refs map[string]string
	// inputs are the engine's input lines replayed and what each gave.
	inputs []replayedInput
	closed bool
}

type replayedInput struct {
	line json.RawMessage
	err  error
}

// newRig opens a new conversation's session with opts' other fields.
func newRig(t *testing.T, opts Options) *rig {
	t.Helper()
	server := hooktest.StartServer(t)
	opts.Server = func() (*tuihooks.HookServer, error) { return server, nil }
	opts.Typing = fastTyping()
	// No machine defaults file: the engine's hooks alone.
	opts.Env = append(opts.Env, defaultsVar+"="+filepath.Join(t.TempDir(), "none.json"))
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir(), Cwd: t.TempDir()}
	ps, err := New(opts).Open(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, s: ps.(*session), pty: &termtest.FakePTY{}, refs: map[string]string{}}
	r.s.Attach(r.pty)
	r.evs = drainEvents(r.s)
	t.Cleanup(func() { r.close() })
	return r
}

func drainEvents(s provider.Session) <-chan []provider.Event {
	out := make(chan []provider.Event, 1)
	go func() {
		var evs []provider.Event
		for ev := range s.Events() {
			evs = append(evs, ev)
		}
		out <- evs
	}()
	return out
}

// close closes the session once.
func (r *rig) close() {
	if !r.closed {
		r.closed = true
		_ = r.s.Close()
	}
}

// events closes the session and returns all its events.
func (r *rig) events() []provider.Event {
	r.t.Helper()
	r.close()
	select {
	case evs := <-r.evs:
		return evs
	case <-time.After(5 * time.Second):
		r.t.Fatal("the session's events did not end")
	}
	return nil
}

// jsonText is s as it is written inside a JSON string (a Windows path's
// backslashes escaped), to put it in a recording's JSON.
func jsonText(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// installed are the hooks the engine installs.
func installed(name string) bool {
	return slices.ContainsFunc(HookEvents, func(h tuihooks.HookSpec) bool { return h.Name == name })
}

// replay drives the session with the first TUI start of recording name
// (keep tells which lines; nil keeps all), and returns the recording.
func (r *rig) replay(name string, keep func(recordings.Line) bool) *recordings.Recording {
	r.t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		r.t.Fatal(err)
	}
	fill := strings.NewReplacer(recordings.Session, r.s.AgentSessionID(), recordings.Dir, jsonText(r.s.Config.Cwd))
	started := false
	for _, l := range rec.Lines {
		if l.Kind == recordings.KindLaunch {
			if started {
				break
			}
			started = l.Transport == recordings.TransportTUI
			continue
		}
		if !started || (keep != nil && !keep(l)) {
			continue
		}
		r.line(l, fill)
	}
	if !started {
		r.t.Fatalf("%s has no TUI start", name)
	}
	return rec
}

// line plays one line of a recording.
func (r *rig) line(l recordings.Line, fill *strings.Replacer) {
	r.t.Helper()
	ctx := context.Background()
	switch l.Kind {
	case recordings.KindHook:
		if !installed(l.Hook) {
			return
		}
		ev, err := tuihooks.ParseHookEvent([]byte(fill.Replace(string(l.Body))))
		if err != nil {
			r.t.Fatal(err)
		}
		r.s.OnHook(ev)
	case recordings.KindStream:
		r.stream(fill.Replace(string(l.Data)))
	case recordings.KindReport:
		if ps, ok := term.ParseProgramStatus(l.Report); ok {
			r.s.OnProgramStatus(ps)
		}
	case recordings.KindInput:
		data := json.RawMessage(fill.Replace(string(l.Data)))
		var in struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			RequestID string `json:"request_id"`
			Allowed   bool   `json:"allowed"`
		}
		if err := json.Unmarshal(data, &in); err != nil {
			r.t.Fatal(err)
		}
		var err error
		switch in.Type {
		case inputCommands.Submit:
			err = r.s.SendPrompt(ctx, provider.Prompt{Text: in.Text, NewTurn: true})
		case inputCommands.Answer:
			err = r.s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: r.refs[in.RequestID], Granted: in.Allowed})
		}
		r.inputs = append(r.inputs, replayedInput{line: data, err: err})
	case recordings.KindKeys:
		if l.Action == recordings.ActionCancel {
			if err := r.s.Cancel(ctx); err != nil {
				r.t.Fatalf("cancel: %v", err)
			}
		}
	}
}

// stream hands one dual output line to the extension as the core's
// reader does.
func (r *rig) stream(line string) {
	var req controlRequest
	if json.Unmarshal([]byte(line), &req) == nil && req.RequestID != "" {
		r.refs[req.RequestID] = req.Request.ToolUseID
	}
	tuihooks.ReadStream(strings.NewReader(line+"\n"), tuihooks.StreamConfig{Running: func() bool { return false }}, tuihooks.StreamHandler{
		Start: r.s.StreamStarted,
		Line:  r.s.StreamLine,
		End: func(end tuihooks.StreamEnd, err error) {
			if end == tuihooks.StreamEnded {
				r.s.StreamEnded(end, err)
			}
		},
	})
}

// inputFile is what the session wrote to its input file, as JSON values.
func (r *rig) inputFile() []any {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(hookInstall.Folder(r.s.Config.StateDir, r.s.Config.SessionID), inputFile))
	if err != nil {
		r.t.Fatal(err)
	}
	var out []any
	for _, l := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		if len(l) == 0 {
			continue
		}
		var v any
		if err := json.Unmarshal(l, &v); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

// written are the replayed input lines that went, as JSON values.
func (r *rig) written() []any {
	var out []any
	for _, in := range r.inputs {
		if in.err == nil {
			var v any
			_ = json.Unmarshal(in.line, &v)
			out = append(out, v)
		}
	}
	return out
}

// checkInputs checks that the input file holds exactly the input lines
// that went, in order.
func (r *rig) checkInputs() {
	r.t.Helper()
	if got, want := r.inputFile(), r.written(); !reflect.DeepEqual(got, want) {
		r.t.Fatalf("input file %v, want %v", got, want)
	}
}

// typed is everything written to the terminal.
func (r *rig) typed() []string {
	writes, _, _ := r.pty.Typed()
	return writes
}

// summary is what an event says, for comparisons; "" for a bare hook
// event.
func summary(ev provider.Event) string {
	switch ev.Kind {
	case 0:
		return ""
	case provider.EvStarted:
		return "started " + ev.Source
	case provider.EvEnded:
		return fmt.Sprintf("ended %s restart=%v", ev.Reason, ev.Restart)
	case provider.EvProcessingStarted:
		return "processing_started"
	case provider.EvBackgroundTurnStarted:
		first, _, _ := strings.Cut(ev.Text, "\n")
		return "background_turn " + first
	case provider.EvPromptSubmitted:
		return "prompt " + ev.Text
	case provider.EvResponse:
		return "response " + ev.Text
	case provider.EvUsage:
		return fmt.Sprintf("usage %d/%d", ev.Usage.Input, ev.Usage.Output)
	case provider.EvToolStarted:
		return "tool_started " + ev.Tool + " " + ev.ToolUseID
	case provider.EvToolFinished:
		return fmt.Sprintf("tool_finished %s %s %v", ev.Tool, ev.ToolUseID, ev.Success)
	case provider.EvPermissionRequested:
		return "permission_requested " + ev.Tool + " " + ev.ToolUseID
	case provider.EvPermissionResolved:
		outcome := map[provider.PermissionOutcome]string{provider.PermissionGranted: "granted",
			provider.PermissionDenied: "denied", provider.PermissionClosed: "closed"}[ev.Resolution]
		return fmt.Sprintf("permission_resolved %s %s", ev.ToolUseID, outcome)
	case provider.EvProcessingFinished:
		if ev.Failure != "" {
			return "processing_finished failure=" + ev.Failure
		}
		return "processing_finished"
	case provider.EvTurnInterrupted:
		return "turn_interrupted"
	case provider.EvNotification:
		return "notification " + ev.Source
	case provider.EvFailed:
		return "failed " + ev.Error.Code
	case provider.EvSubagentStarted:
		return "subagent_started " + ev.SubagentID
	case provider.EvSubagentStopped:
		return "subagent_stopped " + ev.SubagentID
	}
	return fmt.Sprintf("kind %d", ev.Kind)
}

// summaries are the events' summaries, bare hook events left out.
func summaries(evs []provider.Event) []string {
	var out []string
	for _, ev := range evs {
		if s := summary(ev); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// count is how many summaries start with prefix.
func count(sums []string, prefix string) int {
	n := 0
	for _, s := range sums {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

// index is the first summary that starts with prefix, -1 for none.
func index(sums []string, prefix string) int {
	return slices.IndexFunc(sums, func(s string) bool { return strings.HasPrefix(s, prefix) })
}
