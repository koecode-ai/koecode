// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
)

// testdata/programstatus was recorded on the real CLI (2.1.332) in a
// terminal that answered its probe, with every hook's body: recording.jsonl
// has the hooks, the probe ((probe)), the CLI's reports ((status)) and the
// keys typed ((keys)) in order, with the milliseconds since the start;
// screen.vt is the terminal's output while a dialog was open (the last
// 8 KB, from the dialog on), scrubbed of paths, names and e-mails.
//
//   - trust: a new folder, the folder-trust dialog left unanswered;
//   - permission-question: a Bash permission answered in the terminal, then
//     an AskUserQuestion cancelled with Escape (default permission mode);
//   - held: a message of another session, sent from the default
//     permission mode to a session in bypassPermissions, held, then denied;
//   - first-use: the dialog approving an API key of the environment
//     (ANTHROPIC_API_KEY set to a fake key), left unanswered.

// statusReplay is a recording played through a session.
type statusReplay struct {
	mu     sync.Mutex
	events []provider.Event
}

func (r *statusReplay) of(kind provider.EventKind) []provider.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []provider.Event
	for _, ev := range r.events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

// dialogs is the dialogs reported, in order.
func (r *statusReplay) dialogs() []provider.Dialog {
	var out []provider.Dialog
	for _, ev := range r.of(provider.EvDialog) {
		// The same dialog again is its source changing (the screen's,
		// then the CLI's report).
		if n := len(out); n > 0 && out[n-1] == ev.Dialog {
			continue
		}
		out = append(out, ev.Dialog)
	}
	return out
}

// signals are the sources of the dialog events, in order.
func (r *statusReplay) signals() []provider.WaitSignal {
	var out []provider.WaitSignal
	for _, ev := range r.of(provider.EvDialog) {
		out = append(out, ev.Signal)
	}
	return out
}

// replayStatus plays testdata/programstatus/name through a session whose
// terminal shows the recording's screen.vt; withReports false leaves the
// probe and the reports out (a CLI that does not report).
func replayStatus(t *testing.T, name string, withReports bool) *statusReplay {
	t.Helper()
	dir := filepath.Join("testdata", "programstatus", name)
	var entries []recordedEntry
	for _, l := range readJSONLines(t, filepath.Join(dir, "recording.jsonl")) {
		var e recordedEntry
		if err := json.Unmarshal(l, &e); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping(), DialogPoll: 5 * time.Millisecond})
	s.Route = bareRoute(t)
	r := &statusReplay{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range s.Queue.Out() {
			r.mu.Lock()
			r.events = append(r.events, ev)
			r.mu.Unlock()
		}
	}()
	pty := &fakePTY{}
	s.Attach(pty)
	t.Cleanup(func() {
		s.dialogs.close()
		s.drop.disarm()
		s.Queue.Close()
		<-done
	})
	if screen, err := os.ReadFile(filepath.Join(dir, "screen.vt")); err == nil {
		pty.Show(string(screen))
	}
	for _, e := range entries {
		switch e.Hook {
		case "(probe)":
			if withReports {
				s.OnProgramStatus(term.ProgramStatus{Probe: true})
			}
		case "(status)":
			var st term.ProgramStatus
			if err := json.Unmarshal(e.Body, &st); err != nil {
				t.Fatal(err)
			}
			if withReports {
				s.OnProgramStatus(st)
			}
		case "(keys)":
		default:
			var ev tuihooks.HookEvent
			if err := json.Unmarshal(e.Body, &ev); err != nil {
				t.Fatal(err)
			}
			ev.TranscriptPath = ""
			s.OnHook(ev)
		}
		// The dialog watch looks at the screen between two entries, as
		// the session's poll does in the CLI's time.
		s.dialogs.check()
	}
	s.Queue.Push(provider.Event{Text: endMark})
	testutil.Eventually(t, "the replay's events", 5*time.Second, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return hasMark(r.events, endMark)
	})
	return r
}

// The folder-trust dialog is the CLI's report (blocked, kind permission,
// before any hook), not its phrases: with the reports the dialog is
// reported once, as folder trust; without them the phrases on the screen
// still say it.
func TestRecordedFolderTrustReported(t *testing.T) {
	for _, withReports := range []bool{true, false} {
		r := replayStatus(t, "trust", withReports)
		if got := r.dialogs(); !slices.Equal(got, []provider.Dialog{provider.DialogFolderTrust}) {
			t.Fatalf("with reports %v: dialogs %v, want the folder-trust one", withReports, got)
		}
		// Its source: the CLI's report once it reports, the screen
		// before (and always, without reports).
		want := provider.SignalTerminal
		if withReports {
			want = provider.SignalProtocol
		}
		if sigs := r.signals(); len(sigs) == 0 || sigs[len(sigs)-1] != want ||
			!withReports && slices.ContainsFunc(sigs, func(s provider.WaitSignal) bool { return s != want }) {
			t.Fatalf("with reports %v: signals %v, want %s", withReports, sigs, want)
		}
	}
}

// A tool's permission and an AskUserQuestion: the CLI reports blocked
// between the call's PreToolUse and its PermissionRequest, and the
// Notification of the prompt comes six seconds after that request. Neither
// is a dialog of the CLI's nor a held message: the hooks report them.
func TestRecordedPermissionAndQuestionAreNotDialogs(t *testing.T) {
	r := replayStatus(t, "permission-question", true)
	if got := r.of(provider.EvPermissionRequested); len(got) != 2 {
		t.Fatalf("%d permission requests, want the Bash one and the question", len(got))
	}
	if got := r.of(provider.EvPeerMessageHeld); len(got) != 0 {
		t.Fatalf("a permission read as a held message: %+v", got)
	}
	for _, d := range r.dialogs() {
		if d != provider.DialogNone {
			t.Fatalf("a permission read as a dialog: %v", r.dialogs())
		}
	}
}

// A held message is the CLI's blocked report with no call open, and its
// end the report that follows (here idle, the message denied); its screen
// is not a dialog's. Without the reports nothing says it.
func TestRecordedHeldMessage(t *testing.T) {
	r := replayStatus(t, "held", true)
	var held []bool
	for _, ev := range r.of(provider.EvPeerMessageHeld) {
		held = append(held, ev.Held)
	}
	if !slices.Equal(held, []bool{true, false}) {
		t.Fatalf("held message waits %v, want it held then no longer", held)
	}
	for _, d := range r.dialogs() {
		if d != provider.DialogNone {
			t.Fatalf("the held message read as a dialog: %v", r.dialogs())
		}
	}
	if got := replayStatus(t, "held", false).of(provider.EvPeerMessageHeld); len(got) != 0 {
		t.Fatalf("a held message seen with no report: %+v", got)
	}
}

// A first-use dialog reports nothing, though the CLI asked for the
// protocol: its footer on the screen says it.
func TestRecordedFirstUseDialogFromTheScreen(t *testing.T) {
	if p, st := recorded(t, "first-use", "(probe)"), recorded(t, "first-use", "(status)"); p != 1 || st != 0 {
		t.Fatalf("the recording has %d probes and %d reports, want one probe and no report", p, st)
	}
	r := replayStatus(t, "first-use", true)
	if got := r.dialogs(); !slices.Equal(got, []provider.Dialog{provider.DialogOther}) {
		t.Fatalf("dialogs %v, want the first-use one", got)
	}
}

// recorded counts the entries named hook in testdata/programstatus/name.
func recorded(t *testing.T, name, hook string) int {
	t.Helper()
	n := 0
	for _, l := range readJSONLines(t, filepath.Join("testdata", "programstatus", name, "recording.jsonl")) {
		var e recordedEntry
		if json.Unmarshal(l, &e) == nil && e.Hook == hook {
			n++
		}
	}
	return n
}

// statusSession is a session fed by hand, with its events.
func statusSession(t *testing.T) (*session, *boxPTY, *statusReplay) {
	t.Helper()
	s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping()})
	s.Route = bareRoute(t)
	r := &statusReplay{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range s.Queue.Out() {
			r.mu.Lock()
			r.events = append(r.events, ev)
			r.mu.Unlock()
		}
	}()
	pty := &boxPTY{fakePTY: &fakePTY{}}
	pty.holding("")
	s.Attach(pty)
	t.Cleanup(func() {
		s.dialogs.close()
		s.drop.disarm()
		s.Queue.Close()
		<-done
	})
	s.OnHook(tuihooks.HookEvent{HookEventName: "SessionStart", Source: "startup"})
	return s, pty, r
}

func (r *statusReplay) settle(t *testing.T, s *session) {
	t.Helper()
	s.Queue.Push(provider.Event{Text: endMark})
	testutil.Eventually(t, "the session's events", 5*time.Second, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return hasMark(r.events, endMark)
	})
}

func report(state string) term.ProgramStatus {
	return term.ProgramStatus{State: state, App: claudeApp}
}

// An Escape typed in the terminal before any output: the CLI reports idle
// with no record and no Stop, which ends nothing by itself; the prompt back
// in the box ends the turn dropped, its prompt named. The box is the
// user's: nothing is typed into it.
func TestAtRestWithNoRecordEndsTheTurnDropped(t *testing.T) {
	s, pty, r := statusSession(t)
	s.OnProgramStatus(report(term.StatusIdle))
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "Explain TCP."})
	s.OnProgramStatus(report(term.StatusWorking))
	s.OnProgramStatus(report(term.StatusIdle))
	r.settle(t, s)
	if got := r.of(provider.EvTurnInterrupted); len(got) != 0 {
		t.Fatalf("the idle report ended the turn: %+v", got)
	}
	pty.draw("Explain TCP.")
	testutil.Eventually(t, "the turn dropped", 5*time.Second, func() bool { return len(r.of(provider.EvTurnInterrupted)) == 1 })
	got := r.of(provider.EvTurnInterrupted)
	if len(got) != 1 || !got[0].Dropped || got[0].Text != "Explain TCP." {
		t.Fatalf("interrupted ends %+v, want the prompt dropped", got)
	}
	if typed, _, _ := pty.Typed(); len(typed) != 0 {
		t.Fatalf("the engine typed %q into the user's box", typed)
	}
}

// A held message while a background subagent's command still runs: the
// CLI was at rest since that call started, so the blocked report is not
// that call's prompt.
func TestHeldWhileABackgroundCallRuns(t *testing.T) {
	s, _, r := statusSession(t)
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "Start the subagent."})
	s.OnProgramStatus(report(term.StatusWorking))
	s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "toolu_bg", AgentID: "a1", ToolInput: []byte(`{"command":"ping -c 20 127.0.0.1"}`)})
	s.OnHook(tuihooks.HookEvent{HookEventName: "Stop"})
	s.OnProgramStatus(report(term.StatusDone))
	s.OnProgramStatus(term.ProgramStatus{State: term.StatusBlocked, Kind: "permission", App: claudeApp})
	s.OnProgramStatus(report(term.StatusIdle))
	r.settle(t, s)
	var held []bool
	for _, ev := range r.of(provider.EvPeerMessageHeld) {
		held = append(held, ev.Held)
	}
	if !slices.Equal(held, []bool{true, false}) {
		t.Fatalf("held message waits %v, want it held then no longer", held)
	}
}

// The folder-trust dialog the CLI reported lasts until SessionStart, as
// when it is read from the screen: prompts wait until the conversation
// started, though the CLI reports idle once the dialog is answered.
func TestReportedFolderTrustLastsUntilSessionStart(t *testing.T) {
	s := newSession(provider.SessionConfig{SessionID: "s"}, Options{Typing: fastTyping()})
	defer s.dialogs.close()
	defer s.Queue.Close()
	go func() {
		for range s.Queue.Out() {
		}
	}()
	s.Attach(&fakePTY{})
	s.OnProgramStatus(term.ProgramStatus{State: term.StatusBlocked, Kind: "permission", App: claudeApp, Msg: "trust this folder"})
	s.OnProgramStatus(term.ProgramStatus{State: term.StatusClear})
	s.OnProgramStatus(report(term.StatusIdle))
	if d := s.dialogs.check(); d != provider.DialogFolderTrust {
		t.Fatalf("dialog %v before SessionStart, want the folder-trust one", d)
	}
	s.OnHook(tuihooks.HookEvent{HookEventName: "SessionStart", Source: "startup"})
	if d := s.dialogs.check(); d != provider.DialogNone {
		t.Fatalf("dialog %v after SessionStart", d)
	}
}

// A turn that ends with its Stop, a /compact that ends with its
// PostCompact, and a local command the engine typed (which opens no turn)
// are not dropped when the CLI reports idle after them.
func TestAtRestAfterAnEndDropsNothing(t *testing.T) {
	s, _, r := statusSession(t)
	s.OnProgramStatus(report(term.StatusIdle))
	s.OnHook(tuihooks.HookEvent{HookEventName: "UserPromptSubmit", Prompt: "Reply OK."})
	s.OnProgramStatus(report(term.StatusWorking))
	s.OnHook(tuihooks.HookEvent{HookEventName: "Stop"})
	s.OnProgramStatus(report(term.StatusDone))
	s.OnProgramStatus(report(term.StatusIdle))

	s.OnHook(tuihooks.HookEvent{HookEventName: "PreCompact", Trigger: "manual"})
	s.OnProgramStatus(report(term.StatusWorking))
	s.OnHook(tuihooks.HookEvent{HookEventName: "PostCompact", Trigger: "manual"})
	s.OnProgramStatus(report(term.StatusIdle))

	if _, err := s.typePrompt(t.Context(), provider.Prompt{Text: "/model haiku"}); err != nil {
		t.Fatal(err)
	}
	s.OnProgramStatus(report(term.StatusWorking))
	s.OnProgramStatus(report(term.StatusIdle))
	r.settle(t, s)
	if got := r.of(provider.EvTurnInterrupted); len(got) != 0 {
		t.Fatalf("ends reported dropped: %+v", got)
	}
}

// Reports of another program, or of a child record, change nothing.
func TestOnlyTheCLIsRootRecordCounts(t *testing.T) {
	s, _, r := statusSession(t)
	s.OnProgramStatus(term.ProgramStatus{State: term.StatusBlocked, Kind: "permission", App: "brew"})
	s.OnProgramStatus(term.ProgramStatus{State: term.StatusBlocked, Kind: "permission", App: claudeApp, ID: "worker"})
	r.settle(t, s)
	if got := r.of(provider.EvPeerMessageHeld); len(got) != 0 || s.Status.Reporting() {
		t.Fatalf("held %+v, reporting %v: another record counted", got, s.Status.Reporting())
	}
}
