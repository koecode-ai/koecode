// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/recordings"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// The provider against what the real CLI sent (package recordings: Claude
// Code with the scripted model, recordings.Version): fakeclaude replays a
// recording while the test drives the session as the recorder did, and
// the session's events must say what the scenario means. A replay types
// nothing of its own: it waits for the engine to type what the recorder's
// engine typed, and ends (errReplay) on anything else.

// fakeProvider is a provider that runs fakeclaude with its own home and
// env, closed when the test ends, and the fake's log (returned), shown
// when the test fails.
func fakeProvider(t *testing.T, env ...string) (*Provider, string) {
	t.Helper()
	home := t.TempDir()
	log := filepath.Join(t.TempDir(), "fake.log")
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(log)
			t.Logf("fakeclaude log:\n%s", b)
		}
	})
	p := New(Options{Executable: script.Build(t), Shell: "/bin/sh", Home: home, Typing: fastTyping(), DialogPoll: 50 * time.Millisecond,
		// The CLI's home is HOME on Unix and USERPROFILE on Windows.
		Env: append([]string{"HOME=" + home, "USERPROFILE=" + home, script.EnvLog + "=" + log}, env...)})
	t.Cleanup(func() { _ = p.Close() })
	return p, log
}

// recordedWait is how long a replayed event may take.
const recordedWait = 10 * time.Second

// replay opens the engine's session of a CLI that replays recording name,
// in the recording's permission mode and with env added to the fake's,
// starts it in its terminal and waits for its start. It returns the
// driver and the fake's log.
func replay(t *testing.T, name string, env ...string) (*providertest.Driver, string) {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	p, log := fakeProvider(t, append([]string{script.EnvRecording + "=" + name}, env...)...)
	r := providertest.NewRig(t)
	s, err := r.Open(p, nil, "s1", provider.SessionConfig{PermissionMode: koewire.PermissionMode(rec.Meta.PermissionMode)})
	if err != nil {
		t.Fatal(err)
	}
	d := providertest.NewDriver(t, s, r.Cwd, recordedWait)
	s.Attach(r.StartAgent(s, "s1", ""))
	d.Next(provider.EvStarted)
	return d, log
}

// recordedTurns are the scenarios of the TUI's recordings, each driven as
// the recorder drove it (recordings/record_test.go).
var recordedTurns = map[string]func(t *testing.T, d *providertest.Driver){
	"text": func(t *testing.T, d *providertest.Driver) {
		from := d.Turn("[text] Say hello.")
		checkResponse(t, d, from, "Hello from the scripted model. This answer streams in pieces.")
	},
	"permission": func(t *testing.T, d *providertest.Driver) {
		from := d.Mark()
		d.Prompt("[bash] Run the command.")
		ev := d.Next(provider.EvPermissionRequested)
		if ev.Tool != "Bash" || ev.ToolCallID == "" {
			t.Errorf("request %+v, want Bash's with its call", ev)
		}
		d.Answer(ev, true, false)
		d.Next(provider.EvProcessingFinished)
		if !d.Ran(from, "Bash") {
			t.Errorf("Bash did not run: %s", d.Kinds())
		}
		checkResponse(t, d, from, "Done.")
	},
	"permission_refused": func(t *testing.T, d *providertest.Driver) {
		d.Prompt("[bash] Run the command.")
		ev := d.Next(provider.EvPermissionRequested)
		d.Answer(ev, false, false)
		if end := d.Next(provider.EvTurnInterrupted); end.Dropped {
			t.Errorf("the refused turn was dropped: %+v", end)
		}
	},
	"question": func(t *testing.T, d *providertest.Driver) {
		from := d.Mark()
		d.Prompt("[question] Ask me for a color.")
		ev := d.Next(provider.EvPermissionRequested)
		if q := ev.Question; q == nil || len(q.Questions) != 1 || len(q.Questions[0].Options) != 2 || q.Questions[0].Options[0].Label != "Red" {
			t.Fatalf("question %+v, want Red or Blue", ev.Question)
		}
		if err := d.S.AnswerQuestion(testutil.Context(t, recordedWait), provider.QuestionAnswer{Option: 0, ToolUseID: ev.ToolUseID}); err != nil {
			t.Fatal(err)
		}
		d.Next(provider.EvProcessingFinished)
		if !d.Ran(from, "AskUserQuestion") {
			t.Errorf("the question did not end: %s", d.Kinds())
		}
	},
	"mcp": func(t *testing.T, d *providertest.Driver) {
		from := d.Turn("[list-tasks] List the tasks.")
		if !d.Ran(from, "mcp__koecode__list_tasks") {
			t.Errorf("list_tasks did not run: %s", d.Kinds())
		}
	},
	"subagent": func(t *testing.T, d *providertest.Driver) {
		d.Prompt("[task] Ask a subagent to say hi.")
		started := d.Next(provider.EvSubagentStarted)
		if started.SubagentID == "" || started.Source != "general-purpose" {
			t.Errorf("subagent %+v", started)
		}
		if stopped := d.Next(provider.EvSubagentStopped); stopped.SubagentID != started.SubagentID {
			t.Errorf("subagent %s stopped, want %s", stopped.SubagentID, started.SubagentID)
		}
		d.Next(provider.EvProcessingFinished)
	},
	"compact": func(t *testing.T, d *providertest.Driver) {
		d.Turn("[text] Say hello.")
		d.Prompt("/compact")
		d.Next(provider.EvCompactingStarted)
		d.Next(provider.EvCompactingFinished)
	},
	"clear": func(t *testing.T, d *providertest.Driver) {
		first := d.S.AgentSessionID()
		d.Turn("[text] Say hello.")
		d.Prompt("/clear")
		if ended := d.Next(provider.EvEnded); !ended.Restart {
			t.Errorf("end %+v, want a restart", ended)
		}
		if started := d.Next(provider.EvStarted); started.AgentSessionID == "" || started.AgentSessionID == first {
			t.Errorf("new conversation %q after %q", started.AgentSessionID, first)
		}
	},
	"cancel": func(t *testing.T, d *providertest.Driver) {
		d.Prompt("[slow] Write a long answer.")
		d.Next(provider.EvProcessingStarted)
		if err := d.S.Cancel(testutil.Context(t, recordedWait)); err != nil {
			t.Fatal(err)
		}
		if end := d.Next(provider.EvTurnInterrupted); end.Dropped {
			t.Errorf("a turn with output was dropped: %+v", end)
		}
	},
	"failed": func(t *testing.T, d *providertest.Driver) {
		from := d.Mark()
		d.Prompt("[fail] Fail.")
		d.Next(provider.EvProcessingFinished)
		var evs []provider.Event
		for _, k := range []provider.EventKind{provider.EvFailed, provider.EvProcessingFinished} {
			evs = append(evs, d.Since(from, k)...)
		}
		providertest.CheckFailedTurn(t, evs, "")
	},
}

// checkResponse checks the turn since from answered text.
func checkResponse(t *testing.T, d *providertest.Driver, from int, text string) {
	t.Helper()
	var got []string
	for _, ev := range d.Since(from, provider.EvResponse) {
		got = append(got, ev.Text)
	}
	if len(got) == 0 || got[len(got)-1] != text {
		t.Errorf("responses %q, want the last %q", got, text)
	}
}

func TestRecordedTurns(t *testing.T) {
	for _, name := range recordings.Names() {
		if strings.HasPrefix(name, "print_") {
			continue
		}
		run := recordedTurns[name]
		t.Run(name, func(t *testing.T) {
			if run == nil {
				t.Fatalf("no test drives recording %s", name)
			}
			t.Parallel()
			d, log := replay(t, name)
			run(t, d)
			// The engine typed everything the recording waits for.
			testutil.Eventually(t, "the end of the replay", recordedWait, func() bool {
				b, _ := os.ReadFile(log)
				return bytes.Contains(b, []byte("replay done"))
			})
		})
	}
}

// recordedPrints are what the plan agent's exit must hold for each
// recording of `claude -p`.
var recordedPrints = map[string]func(t *testing.T, e provider.PrintExit){
	"print_text": func(t *testing.T, e provider.PrintExit) {
		if e.Failure != "" || e.ResultText != "Hello from the scripted model. This answer streams in pieces." {
			t.Errorf("exit %+v", e)
		}
	},
	"print_tool": func(t *testing.T, e provider.PrintExit) {
		if e.Failure != "" || e.ResultText != "Done." || !slices.Contains(e.LastCommands, "Bash: echo hi") {
			t.Errorf("exit %+v", e)
		}
	},
	// The refusal is the tool's: the job goes on and ends well.
	"print_denied": func(t *testing.T, e provider.PrintExit) {
		if e.Failure != "" || e.ResultText != "Done." {
			t.Errorf("exit %+v", e)
		}
	},
	"print_mcp": func(t *testing.T, e provider.PrintExit) {
		if e.Failure != "" || e.ResultText != "Done." {
			t.Errorf("exit %+v", e)
		}
	},
	// The API's 400 (an error result of subtype success, exit code 1) is
	// a failure of the job; the scripted model's words name no cause of
	// the service, so it is the agent's own.
	"print_failed": func(t *testing.T, e provider.PrintExit) {
		if !strings.Contains(e.Failure, "API Error: 400") || e.External || e.CannotRun != nil {
			t.Errorf("exit %+v", e)
		}
	},
}

func TestRecordedPrints(t *testing.T) {
	for _, name := range recordings.Names() {
		if !strings.HasPrefix(name, "print_") {
			continue
		}
		check := recordedPrints[name]
		t.Run(name, func(t *testing.T) {
			if check == nil {
				t.Fatalf("no test checks recording %s", name)
			}
			t.Parallel()
			h := newHarness(t, PrintOptions{})
			h.runner.opts.Env = []string{script.EnvRecording + "=" + name}
			check(t, wait(t, h.launch(printJob(t)), 20*time.Second))
		})
	}
}
