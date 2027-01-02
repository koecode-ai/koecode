// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// The cancels of testdata/interrupt were recorded on the real CLI
// (recordedCLI, session.TestRecordClaudeCancels): the hooks in order, the
// prompts the engine typed, the CLI's reports of its state (OSC 7501,
// (status)), the Escape, the input box after it, and the transcripts.
// These tests replay each through a session of that CLI: the hooks to
// onHook, the Escape through Cancel, the box on a terminal that wakes the
// session on each change, and the transcript to onTranscript (the lines
// before those the Escape wrote when the turn ends or the Escape is typed,
// the rest right after the Escape).

// recordedCLI is the CLI the recordings were made with (each transcript
// line names it: TestInterruptFixturesVersion).
var recordedCLI = agentkit.Version("2.1.337")

// recordedEntry is one line of a recording's hooks.jsonl.
type recordedEntry struct {
	At   int64           `json:"at_ms"`
	Hook string          `json:"hook"`
	Body json.RawMessage `json:"body"`
}

// boxPTY is a fakePTY whose input box is drawn by the recording, waking
// the session's reader of the screen as the engine's terminal does.
type boxPTY struct {
	*fakePTY
	nmu sync.Mutex
	// notified are the readers woken on each output, each with a channel
	// closed once it stops.
	notified map[chan<- struct{}]chan struct{}
}

func (p *boxPTY) NotifyOutput(ch chan<- struct{}) func() {
	p.nmu.Lock()
	defer p.nmu.Unlock()
	if p.notified == nil {
		p.notified = map[chan<- struct{}]chan struct{}{}
	}
	stopped := make(chan struct{})
	p.notified[ch] = stopped
	return func() {
		p.nmu.Lock()
		defer p.nmu.Unlock()
		if p.notified[ch] == stopped {
			delete(p.notified, ch)
			close(stopped)
		}
	}
}

// draw shows text in the box, as output of the CLI, and returns once each
// reader woken for it read the box after it was drawn, or stopped: a
// recording's next draw never replaces a box no reader saw. A reader takes
// one wake at a time and reads the box after each, so once its channel
// took as many wakes as it holds and two more, the reader received one
// sent after the draw and came back for the next: its read of the drawn
// box is over. Every wake is sent whole, never dropped.
func (p *boxPTY) draw(text string) {
	p.holding(text)
	p.nmu.Lock()
	readers := maps.Clone(p.notified)
	p.nmu.Unlock()
	for ch, stopped := range readers {
		for range cap(ch) + 2 {
			select {
			case ch <- struct{}{}:
			case <-stopped:
			}
		}
	}
}

func (p *boxPTY) boxText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return *p.box
}

// recordHost is the engine's records of the prompts it typed, by text
// (provenance.Host): the first hook of a prompt takes its record, and
// with it the prompt's message id.
type recordHost struct {
	provider.AllowAll
	mu  sync.Mutex
	ids map[string]string
	// took are the texts whose record a hook took, in order.
	took []string
}

// record gives the prompt text the message id id.
func (h *recordHost) record(text, id string) {
	h.mu.Lock()
	h.ids[text] = id
	h.mu.Unlock()
}

func (h *recordHost) PromptSubmitted(_, text string) provider.PromptContext {
	h.mu.Lock()
	defer h.mu.Unlock()
	id, ok := h.ids[text]
	if !ok {
		return provider.PromptContext{}
	}
	delete(h.ids, text)
	h.took = append(h.took, text)
	return provider.PromptContext{MessageID: id}
}

// taken is the texts whose record a hook took, in order.
func (h *recordHost) taken() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.took)
}

func (h *recordHost) PromptSent(sessionID string, p provider.Prompt) provider.PromptContext {
	return h.PromptSubmitted(sessionID, p.Text)
}

// escapeMark and endMark are pushed among the session's events to place
// the Escape and the end of the replay.
const (
	escapeMark = "(escape)"
	endMark    = "(end)"
)

// replayed is a recording played through a session.
type replayed struct {
	entries []recordedEntry
	pty     *boxPTY
	s       *session
	// host answers the hooks of a routed replay.
	host   *recordHost
	mu     sync.Mutex
	events []provider.Event
}

// all is every event so far.
func (r *replayed) all() []provider.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]provider.Event(nil), r.events...)
}

// afterEscape is the events after the Escape, without the marks.
func (r *replayed) afterEscape() []provider.Event {
	var out []provider.Event
	seen := false
	for _, ev := range r.all() {
		switch {
		case ev.Kind == 0 && ev.Text == escapeMark:
			seen = true
		case ev.Kind == 0:
		case seen:
			out = append(out, ev)
		}
	}
	return out
}

// hook is the body of the recording's first hook named name that has
// field set.
func (r *replayed) hook(t *testing.T, name, field string) map[string]any {
	t.Helper()
	for _, e := range r.entries {
		if e.Hook != name {
			continue
		}
		var b map[string]any
		if json.Unmarshal(e.Body, &b) == nil && (field == "" || b[field] != nil) {
			return b
		}
	}
	t.Fatalf("no %s hook with %s in the recording", name, field)
	return nil
}

func readJSONLines(t *testing.T, path string) [][]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) > 0 {
			out = append(out, append([]byte(nil), sc.Bytes()...))
		}
	}
	return out
}

// interruptionRecord is the index of the transcript's first main-thread
// interruption record, or len(lines); with rejection, of the first line
// the Escape wrote (a stopped tool's refusal comes before the record).
func interruptionRecord(lines [][]byte, rejection ...bool) int {
	for i, l := range lines {
		tl, ok := decodeLine(l)
		if !ok || tl.IsSidechain || tl.Type != "user" || tl.Message == nil {
			continue
		}
		for _, p := range tl.Message.Content.userParts() {
			if p.result == nil || len(rejection) > 0 && p.result.rejected() {
				return i
			}
		}
	}
	return len(lines)
}

// transcriptTimes are the times of a recording's transcript lines on its
// hooks' clock: each line's timestamp from the first prompt's, which is the
// first UserPromptSubmit's time (a line without one takes the line's
// before it).
func transcriptTimes(t *testing.T, lines [][]byte, entries []recordedEntry) []int64 {
	t.Helper()
	var anchor int64 = -1
	for _, e := range entries {
		if e.Hook == "UserPromptSubmit" {
			anchor = e.At
			break
		}
	}
	if anchor < 0 {
		t.Fatal("the recording has no UserPromptSubmit to place its transcript")
	}
	out := make([]int64, len(lines))
	var first time.Time
	var last int64
	for i, l := range lines {
		var ts struct {
			Timestamp string `json:"timestamp"`
		}
		_ = json.Unmarshal(l, &ts)
		if at, err := time.Parse(time.RFC3339Nano, ts.Timestamp); err == nil {
			if first.IsZero() {
				first = at
			}
			last = anchor + at.Sub(first).Milliseconds()
		}
		out[i] = last
	}
	return out
}

// replayInterrupt plays testdata/interrupt/name through a session; the
// hooks named in without are left out.
func replayInterrupt(t *testing.T, name string, without ...string) *replayed {
	t.Helper()
	return replayRecording(t, name, func(e recordedEntry) bool { return !slices.Contains(without, e.Hook) })
}

// replayOption changes how a recording is played.
type replayOption int

// lateTranscript gives the transcript lines the Escape wrote after the
// CLI's next idle report instead of right after the Escape: the CLI
// writes its transcript every 100 ms, after the report.
const lateTranscript replayOption = 1

// engineTypes types each "(typed)" prompt as the engine does for a
// client's prompt (SendPrompt) instead of as the user does in the agent's
// terminal.
const engineTypes replayOption = 2

// transcriptAfterInterrupt gives the transcript lines of the interrupted
// turn only after the Interrupt hook, as the CLI writes them: when the hook
// came, the transcript of tool and streaming had none of the turn's
// output yet (measured on 2.1.337).
const transcriptAfterInterrupt replayOption = 3

// routed posts each hook to the session's own hook route (RouteConfig),
// which answers it with the replay's host (replayed.host), instead of
// giving it to the session (OnHook): the route's part (the answer, the
// message id it finds) is played too.
const routed replayOption = 5

// timedTranscript gives each transcript line when its time came among the
// hooks (the first prompt's line is the first UserPromptSubmit's), instead
// of the whole transcript at the main thread's first Stop: a recording
// whose turns go on after that Stop needs its lines in order.
const timedTranscript replayOption = 4

// replayRecording plays testdata/interrupt/name through a session, with
// the entries keep takes.
func replayRecording(t *testing.T, name string, keep func(recordedEntry) bool, opts ...replayOption) *replayed {
	t.Helper()
	return replayDir(t, filepath.Join("testdata", "interrupt", name), recordedCLI, keep, opts...)
}

// replayDir plays the recording in dir, made with CLI version, through a
// session, with the entries keep takes.
func replayDir(t *testing.T, dir string, version agentkit.Version, keep func(recordedEntry) bool, opts ...replayOption) *replayed {
	t.Helper()
	r := &replayed{}
	for _, l := range readJSONLines(t, filepath.Join(dir, "hooks.jsonl")) {
		var e recordedEntry
		if err := json.Unmarshal(l, &e); err != nil {
			t.Fatal(err)
		}
		if keep(e) {
			r.entries = append(r.entries, e)
		}
	}
	lines := readJSONLines(t, filepath.Join(dir, "transcript.jsonl"))
	cut := interruptionRecord(lines, true)

	s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping()})
	s.Route = bareRoute(t)
	viaRoute := slices.Contains(opts, routed)
	if viaRoute {
		r.host = &recordHost{ids: map[string]string{}}
		s.Host = r.host
		route, err := hooktest.StartServer(t).Register(s.RouteConfig("", nil))
		if err != nil {
			t.Fatal(err)
		}
		s.Route = route
	}
	r.s = s
	s.version = version
	afterInterrupt := slices.Contains(opts, transcriptAfterInterrupt)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range s.Queue.Out() {
			r.mu.Lock()
			r.events = append(r.events, ev)
			r.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		s.drop.disarm()
		s.Queue.Close()
		<-done
	})
	r.pty = &boxPTY{fakePTY: &fakePTY{}}
	r.pty.holding("")
	s.Attach(r.pty)
	ctx := context.Background()

	fed, typed := 0, 0
	feed := func(upTo int) {
		for ; fed < upTo; fed++ {
			for _, te := range ParseTranscriptLine(lines[fed], time.Time{}) {
				s.onTranscript(te)
			}
		}
	}
	timed := slices.Contains(opts, timedTranscript)
	var lineAt []int64
	if timed {
		lineAt = transcriptTimes(t, lines, r.entries)
	}
	for _, e := range r.entries {
		if timed {
			upTo := fed
			for upTo < len(lines) && lineAt[upTo] <= e.At {
				upTo++
			}
			feed(upTo)
		}
		switch e.Hook {
		case "(typed)":
			var b struct {
				Prompt string `json:"prompt"`
			}
			_ = json.Unmarshal(e.Body, &b)
			if viaRoute {
				// The engine records the prompt before it types it: M1,
				// M2… in the order typed.
				typed++
				r.host.record(b.Prompt, "M"+strconv.Itoa(typed))
			}
			if slices.Contains(opts, engineTypes) {
				if err := s.SendPrompt(ctx, provider.Prompt{Text: b.Prompt}); err != nil {
					t.Fatalf("sending %q: %v", b.Prompt, err)
				}
			} else if _, err := s.typePrompt(ctx, provider.Prompt{Text: b.Prompt}); err != nil {
				t.Fatalf("typing %q: %v", b.Prompt, err)
			}
		case "(escape)", "(deny)":
			// The engine's cancel, or its refusal of the request the CLI
			// shows (AnswerPermission).
			if !afterInterrupt {
				feed(cut)
			}
			s.Queue.Push(provider.Event{Text: escapeMark})
			if e.Hook == "(deny)" {
				if err := s.AnswerPermission(ctx, provider.PermissionAnswer{}); err != nil {
					t.Fatalf("AnswerPermission: %v", err)
				}
			} else if err := s.Cancel(ctx); err != nil {
				t.Fatalf("Cancel: %v", err)
			}
			if !slices.Contains(opts, lateTranscript) && !afterInterrupt {
				feed(len(lines))
			}
		case "(probe)", "(terminal)":
			// A prompt typed in the terminal: its box and hooks follow.
		case "(status)":
			var st term.ProgramStatus
			if err := json.Unmarshal(e.Body, &st); err != nil {
				t.Fatal(err)
			}
			s.OnProgramStatus(st)
			if st.State == term.StatusIdle && fed == cut && slices.Contains(opts, lateTranscript) {
				feed(len(lines))
			}
		case "(box)":
			var b struct {
				Box string `json:"box"`
			}
			_ = json.Unmarshal(e.Body, &b)
			if b.Box != "(no box)" {
				r.pty.draw(b.Box)
			}
		default:
			var ev tuihooks.HookEvent
			if err := json.Unmarshal(e.Body, &ev); err != nil {
				t.Fatal(err)
			}
			ev.TranscriptPath = ""
			if ev.HookEventName == "Stop" && ev.AgentID == "" && !timed {
				feed(cut)
			}
			if viaRoute {
				var body map[string]any
				if err := json.Unmarshal(e.Body, &body); err != nil {
					t.Fatal(err)
				}
				delete(body, "transcript_path")
				if code, _ := hooktest.Post(t, s.Route.URL(), body); code != http.StatusOK {
					t.Fatalf("%s: status %d", ev.HookEventName, code)
				}
			} else {
				s.OnHook(ev)
			}
			if ev.HookEventName == "Interrupt" && afterInterrupt {
				feed(len(lines))
			}
		}
	}
	feed(len(lines))
	s.Queue.Push(provider.Event{Text: endMark})
	testutil.Eventually(t, "the replay's events", 5*time.Second, func() bool {
		evs := r.all()
		return len(evs) > 0 && evs[len(evs)-1].Kind == 0 && evs[len(evs)-1].Text == endMark ||
			hasMark(evs, endMark)
	})
	return r
}

func hasMark(evs []provider.Event, mark string) bool {
	for _, ev := range evs {
		if ev.Kind == 0 && ev.Text == mark {
			return true
		}
	}
	return false
}

func ofKind(evs []provider.Event, kind provider.EventKind) []provider.Event {
	var out []provider.Event
	for _, ev := range evs {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

// hookEnd is the one end of the turn after the Escape, which must be the
// Interrupt hook's: not dropped, no other end, no refused tool.
func hookEnd(t *testing.T, r *replayed) provider.Event {
	t.Helper()
	after := r.afterEscape()
	ends := ofKind(after, provider.EvTurnInterrupted)
	if len(ends) != 1 || ends[0].Dropped || ends[0].HookName != "Interrupt" {
		t.Fatalf("interrupted ends after the Escape: %+v", ends)
	}
	if n := len(ofKind(after, provider.EvProcessingFinished)) + len(ofKind(after, provider.EvToolRejected)); n != 0 {
		t.Fatalf("%d other ends after the Escape: %+v", n, after)
	}
	return ends[0]
}

// TestRecordedInterruptDuringReply: Escape while the reply streams, after a
// first text and a tool. The CLI sends its Interrupt hook (source user,
// reason stop, via terminal) and no Stop: it is the one end of the turn,
// interrupted. The interruption record the CLI writes to the transcript after
// it ends nothing.
func TestRecordedInterruptDuringReply(t *testing.T) {
	r := replayInterrupt(t, "reply")
	b := r.hook(t, "Interrupt", "reason")
	if b["source"] != "user" || b["reason"] != "stop" || b["via"] != "terminal" || b["prompt_id"] == nil {
		t.Fatalf("the Interrupt hook: %v", b)
	}
	hookEnd(t, r)
}

// TestRecordedInterruptDuringTool: Escape while Bash runs. The CLI fires its
// Interrupt hook and no PostToolUse nor Stop: the turn ends interrupted,
// once. The tool's rejection it writes to the transcript later ends nothing.
func TestRecordedInterruptDuringTool(t *testing.T) {
	r := replayRecording(t, "tool", func(recordedEntry) bool { return true }, transcriptAfterInterrupt)
	hookEnd(t, r)
}

// TestRecordedInterruptWhileTheFirstTextStreams: Escape while the reply's
// first text streams, nothing of it in the transcript yet. The Interrupt
// hook cannot tell this turn from one the CLI drops: it ends the turn, the
// box is watched, and the reply the CLI then writes says it kept the turn,
// ending the watch with no drop.
func TestRecordedInterruptWhileTheFirstTextStreams(t *testing.T) {
	r := replayRecording(t, "streaming", func(recordedEntry) bool { return true }, transcriptAfterInterrupt)
	hookEnd(t, r)
	if len(ofKind(r.afterEscape(), provider.EvResponse)) == 0 {
		t.Fatal("no reply read after the Interrupt")
	}
	r.s.drop.mu.Lock()
	armed := r.s.drop.armed
	r.s.drop.mu.Unlock()
	if armed != nil {
		t.Fatal("the box is still watched after the reply: the prompt recalled into it would read as dropped")
	}
}

// TestRecordedDropAfterTheInterrupt: Escape once the model has the prompt
// and before it answered. The CLI sends its Interrupt hook, which ends the
// turn, then puts the prompt back in its box and leaves it out of the
// conversation: the session reports the prompt dropped after the end, and
// empties the box the engine's Escape filled.
func TestRecordedDropAfterTheInterrupt(t *testing.T) {
	r := replayInterrupt(t, "dropped")
	prompt := r.hook(t, "UserPromptSubmit", "prompt")["prompt"]
	var ends []provider.Event
	testutil.Eventually(t, "the prompt dropped and the box emptied", 5*time.Second, func() bool {
		ends = ofKind(r.afterEscape(), provider.EvTurnInterrupted)
		return len(ends) == 2 && r.pty.boxText() == ""
	})
	if ends[0].Dropped || ends[0].HookName != "Interrupt" {
		t.Fatalf("first end %+v, want the Interrupt hook's", ends[0])
	}
	if !ends[1].Dropped || ends[1].Text != prompt || ends[1].MessageID == "" {
		t.Fatalf("second end %+v, want the prompt %q dropped", ends[1], prompt)
	}
}

// TestRecordedRefusedPermission: Escape in the CLI's permission dialog.
// The Interrupt hook (reason permission_denied) ends the turn and closes
// the request it showed, denied; the refusal the CLI writes to the
// transcript after it ends nothing.
func TestRecordedRefusedPermission(t *testing.T) {
	r := replayRecording(t, "refused", func(recordedEntry) bool { return true }, transcriptAfterInterrupt)
	if b := r.hook(t, "Interrupt", "reason"); b["reason"] != "permission_denied" {
		t.Fatalf("the Interrupt hook: %v", b)
	}
	call := r.hook(t, "PreToolUse", "tool_use_id")["tool_use_id"]
	var kinds []provider.EventKind
	for _, ev := range r.afterEscape() {
		switch ev.Kind {
		case provider.EvPermissionResolved:
			if ev.ToolUseID != call || ev.Resolution != provider.PermissionDenied {
				t.Errorf("request closed %+v, want %v denied", ev, call)
			}
		case provider.EvTurnInterrupted:
		default:
			continue
		}
		kinds = append(kinds, ev.Kind)
	}
	if len(kinds) != 2 || kinds[0] != provider.EvPermissionResolved || kinds[1] != provider.EvTurnInterrupted {
		t.Fatalf("after the Escape %v, want the request denied then the turn interrupted", kinds)
	}
	hookEnd(t, r)
}

// TestRecordedRefusalByTheEngine: the engine refuses the request the CLI
// shows, a permission or an AskUserQuestion, with the keys of its answer
// (PermissionKeys: Escape). The CLI ends the turn with its Interrupt hook,
// reason permission_denied, as for an Escape typed in its terminal; the
// request is the engine's to close (it answered it), so the hook closes
// no other one, and the refusal written to the transcript ends nothing.
func TestRecordedRefusalByTheEngine(t *testing.T) {
	for _, name := range []string{"refused-engine", "question-refused"} {
		t.Run(name, func(t *testing.T) {
			r := replayRecording(t, name, func(recordedEntry) bool { return true }, transcriptAfterInterrupt)
			if b := r.hook(t, "Interrupt", "reason"); b["reason"] != interruptRefused {
				t.Fatalf("the Interrupt hook: %v", b)
			}
			if got := ofKind(r.afterEscape(), provider.EvPermissionResolved); len(got) != 0 {
				t.Fatalf("requests closed by the hook after the engine's refusal: %+v", got)
			}
			if _, _, err := r.s.Requests.Answering(""); err == nil {
				t.Fatal("a request is still open after the refusal")
			}
			w, _, _ := r.pty.Typed()
			if !slices.Contains(w, keyEscape) || slices.Contains(w, "3") {
				t.Fatalf("keys typed %q, want the refusal as Escape", w)
			}
			hookEnd(t, r)
		})
	}
}

// TestRecordedInterruptDuringSubagent: the CLI runs
// the Agent call in the background (its PostToolUse comes at once, naming
// the subagent: agentId), so the main turn was in its own Bash when the
// Escape came. The Interrupt hook ends the main turn only: the subagent's
// lines (isSidechain, in their own transcript) give no event, and the
// subagent goes on until its own end (its SubagentStop, then the task
// notification naming it).
func TestRecordedInterruptDuringSubagent(t *testing.T) {
	r := replayInterrupt(t, "subagent")
	started := r.hook(t, "SubagentStart", "agent_id")["agent_id"]
	launched, _ := r.hook(t, "PostToolUse", "tool_response")["tool_response"].(map[string]any)
	if launched["agentId"] != started {
		t.Fatalf("the Agent call's result names %v, the subagent is %v", launched["agentId"], started)
	}
	subs, _ := filepath.Glob(filepath.Join("testdata", "interrupt", "subagent", "subagents", "*.jsonl"))
	if len(subs) == 0 {
		t.Fatal("no subagent transcript in the recording")
	}
	for _, f := range subs {
		for _, l := range readJSONLines(t, f) {
			if !bytes.Contains(l, []byte(`"isSidechain":true`)) {
				t.Fatalf("a subagent line without isSidechain: %.200s", l)
			}
			if evs := ParseTranscriptLine(l, time.Time{}); len(evs) != 0 {
				t.Fatalf("a sidechain line gave %v", evs)
			}
		}
	}
	after := r.afterEscape()
	interrupted, stopped := -1, -1
	for i, ev := range after {
		switch {
		case ev.Kind == provider.EvTurnInterrupted:
			if interrupted >= 0 || ev.HookName != "Interrupt" {
				t.Fatalf("interrupted ends: %+v", after)
			}
			interrupted = i
		case ev.Kind == provider.EvSubagentStopped && ev.SubagentID == started:
			stopped = i
		case ev.Kind == provider.EvToolRejected:
			t.Fatalf("a refused tool after the Escape: %+v", ev)
		case ev.Kind == provider.EvProcessingFinished && interrupted < 0:
			t.Fatalf("a finished end before the Interrupt: %+v", after)
		}
	}
	if interrupted < 0 || stopped < interrupted {
		t.Fatalf("interrupted at %d, subagent stopped at %d: %+v", interrupted, stopped, after)
	}
}

// TestRecordedInterruptDuringCompaction: Escape during a /compact. The CLI
// writes no interruption record and sends no Stop nor PostCompact: it puts
// the command back in its input box, with the hint of its arguments. That is
// the end of the turn: dropped, and the box emptied.
func TestRecordedInterruptDuringCompaction(t *testing.T) {
	r := replayInterrupt(t, "compact")
	for _, ev := range r.afterEscape() {
		switch ev.Kind {
		case provider.EvProcessingFinished, provider.EvCompactingFinished, provider.EvToolRejected:
			t.Fatalf("the CLI ended the compaction with %+v", ev)
		}
	}
	dropped := waitDropped(t, r)
	if dropped.Text != "/compact" {
		t.Fatalf("dropped %q, want /compact", dropped.Text)
	}
}

// A /compact typed in the agent's terminal sends no UserPromptSubmit, so the
// dropped-turn watch cannot be armed on the prompt the CLI last took. The
// manual PreCompact names the command the CLI took, so the same recording
// with /compact typed in the terminal ends dropped, with the box emptied.
func TestRecordedInterruptOfACompactTypedInTheTerminal(t *testing.T) {
	r := replayRecording(t, "compact", func(e recordedEntry) bool {
		return e.Hook != "(typed)" || !bytes.Contains(e.Body, []byte(`"/compact"`))
	})
	for _, e := range r.entries {
		if e.Hook == "UserPromptSubmit" && bytes.Contains(e.Body, []byte("/compact")) {
			t.Fatal("the recording has a UserPromptSubmit for /compact")
		}
	}
	dropped := waitDropped(t, r)
	if dropped.Text != "/compact" || dropped.MessageID != "" {
		t.Fatalf("dropped %q (id %q), want /compact with no prompt id", dropped.Text, dropped.MessageID)
	}
}

// TestRecordedEscapeAfterTheEnd: the Escape comes after the Stop. The CLI
// writes nothing and the box stays empty: the Stop ended the turn and the
// late Escape ends nothing.
func TestRecordedEscapeAfterTheEnd(t *testing.T) {
	r := replayInterrupt(t, "after-end")
	if n := len(ofKind(r.all(), provider.EvProcessingFinished)); n != 1 {
		t.Fatalf("%d finished ends, want the Stop's", n)
	}
	for _, ev := range r.afterEscape() {
		switch ev.Kind {
		case provider.EvTurnInterrupted, provider.EvProcessingFinished, provider.EvToolRejected:
			t.Fatalf("the late Escape gave %+v", ev)
		}
	}
	if box := r.pty.boxText(); box != "" {
		t.Fatalf("box %q after the late Escape", box)
	}
}

// TestRecordedCancelBeforeOutput: Escape right after UserPromptSubmit,
// while the hooks still check the prompt. It never reaches the model: the
// CLI writes no transcript at all, sends no Stop nor Interrupt, and shows
// the prompt back in its input box: that is the turn's end, reported as
// dropped with the prompt the CLI took, and the box is emptied.
func TestRecordedCancelBeforeOutput(t *testing.T) {
	r := replayInterrupt(t, "no-output")
	for _, e := range r.entries {
		if e.Hook == "Stop" || e.Hook == "Interrupt" {
			t.Fatalf("the recording has a %s", e.Hook)
		}
	}
	if lines := readJSONLines(t, filepath.Join("testdata", "interrupt", "no-output", "transcript.jsonl")); interruptionRecord(lines) != len(lines) {
		t.Fatal("the recording has an interruption record")
	}
	prompt := r.hook(t, "UserPromptSubmit", "prompt")["prompt"]
	dropped := waitDropped(t, r)
	if dropped.Text != prompt {
		t.Fatalf("dropped %q, want the prompt %q", dropped.Text, prompt)
	}
}

// waitDropped waits for the dropped end and the box emptied.
func waitDropped(t *testing.T, r *replayed) provider.Event {
	t.Helper()
	var dropped provider.Event
	testutil.Eventually(t, "the turn dropped and the box emptied", 5*time.Second, func() bool {
		evs := ofKind(r.afterEscape(), provider.EvTurnInterrupted)
		if len(evs) == 0 || r.pty.boxText() != "" {
			return false
		}
		dropped = evs[0]
		return true
	})
	if !dropped.Dropped {
		t.Fatalf("the end %+v is not a dropped turn", dropped)
	}
	if n := len(ofKind(r.afterEscape(), provider.EvTurnInterrupted)); n != 1 {
		t.Fatalf("%d interrupted ends, want 1", n)
	}
	return dropped
}

// TestInterruptFixturesScrubbed: no recording holds a home path,
// the user's name or an e-mail address.
func TestInterruptFixturesScrubbed(t *testing.T) {
	forbidden := []*regexp.Regexp{
		regexp.MustCompile(`/Users/[^/"\s]+`),
		regexp.MustCompile(`/home/[^/"\s]+`),
		regexp.MustCompile(`/var/folders/`),
		regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`),
	}
	allowed := map[string]bool{"/home/user": true, "someone@example.com": true}
	var name string
	if u, err := user.Current(); err == nil && len(u.Username) > 3 && u.Username != "user" {
		name = u.Username
	}
	files := 0
	err := filepath.WalkDir(filepath.Join("testdata", "interrupt"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, re := range forbidden {
			for _, m := range re.FindAllString(string(data), -1) {
				if !allowed[m] {
					t.Errorf("%s holds %q", path, m)
				}
			}
		}
		if name != "" && strings.Contains(string(data), name) {
			t.Errorf("%s holds the user's name", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no recordings")
	}
}

// A CLI that does not report its state (no probe answered, an older CLI) has
// its box read instead: the same recordings without the CLI's reports end the
// same way, the dropped turns from the prompt back in the box.
func TestRecordedCancelsWithoutReports(t *testing.T) {
	for _, name := range []string{"no-output", "compact"} {
		r := replayInterrupt(t, name, "(status)", "(probe)")
		if got := waitDropped(t, r).Text; got == "" {
			t.Fatalf("%s: dropped with no prompt", name)
		}
	}
	r := replayInterrupt(t, "reply", "(status)", "(probe)")
	ends := ofKind(r.afterEscape(), provider.EvTurnInterrupted)
	if len(ends) != 1 || ends[0].Dropped {
		t.Fatalf("reply: interrupted ends %+v", ends)
	}
}

// An Escape typed in the terminal, which the engine did not cause: the
// CLI's idle report arms the watch of the box, and the prompt back in the
// box ends the turn dropped; the box is the user's and stays as it is.
func TestRecordedDropOfAnEscapeTypedInTheTerminal(t *testing.T) {
	r := replayInterrupt(t, "no-output", "(escape)")
	testutil.Eventually(t, "the turn dropped", 5*time.Second, func() bool {
		ends := ofKind(r.all(), provider.EvTurnInterrupted)
		return len(ends) == 1 && ends[0].Dropped && ends[0].Text == "Reply with the single word OK."
	})
	if box := r.pty.boxText(); box != "Reply with the single word OK." {
		t.Fatalf("box %q, want the user's prompt left in it", box)
	}
}

// TestInterruptFixturesVersion: every recording was made with recordedCLI,
// a CLI the provider runs.
func TestInterruptFixturesVersion(t *testing.T) {
	if !recordedCLI.AtLeast(MinVersion) {
		t.Fatalf("recordedCLI %s is older than MinVersion %s", recordedCLI, MinVersion)
	}
	version := regexp.MustCompile(`"version":"(\d+\.\d+\.\d+)"`)
	err := filepath.WalkDir(filepath.Join("testdata", "interrupt"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") || filepath.Base(path) == "hooks.jsonl" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range version.FindAllStringSubmatch(string(data), -1) {
			if m[1] != recordedCLI.String() {
				t.Errorf("%s was written by %s, want %s", path, m[1], recordedCLI)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
