// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/printrun"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

// rawJSON is v as JSON, for a message that holds a path, which a Windows
// path's backslashes would break if written in by hand.
func rawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// printRig is the common plan-agent runner driving the fake ACP agent
// under the owner run/<job>.
func printRig(t *testing.T, sc script.Script) (*rig, *printrun.Runner) {
	t.Helper()
	r := newRig(t, sc)
	return r, r.PrintRunner(r.p)
}

// runJob launches job and waits for its exit.
func runJob(t *testing.T, r *rig, pr *printrun.Runner, job provider.PrintJob, during func()) provider.PrintExit {
	t.Helper()
	return r.RunJob(pr, job, during)
}

// A plan agent on an ACP agent runs its prompt as one turn and reports
// its answer; each permission it asks is answered at once by the plan
// agent's rule: a write in its worktree is allowed, one outside refused,
// and the turn never waits for a person.
func TestPrintRunnerPermissions(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "elsewhere.go")
	ask := func(id string) *script.Request {
		return &script.Request{Method: "session/request_permission", Params: json.RawMessage(`{"toolCall":{"toolCallId":"` + id + `"},"options":[
		{"optionId":"a1","name":"Allow","kind":"allow_once"},{"optionId":"r1","name":"Reject","kind":"reject_once"}]}`)}
	}
	sc := script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{ToolCall: &script.ToolCall{ID: "in", Title: "Edit main.go", Kind: "edit", Paths: []string{"main.go"}, RawInput: json.RawMessage(`{"path":"main.go"}`)}},
		{Request: ask("in")},
		{ToolCall: &script.ToolCall{ID: "out", Title: "Edit elsewhere.go", Kind: "edit", Paths: []string{outside}, RawInput: rawJSON(t, map[string]string{"path": outside})}},
		{Request: ask("out")},
		{Text: "all done"},
	}}}}
	sc.Modes = json.RawMessage(agyModes)
	r, pr := printRig(t, sc)
	r.modeIDs = agentModeIDs("agy")
	exit := runJob(t, r, pr, provider.PrintJob{ID: "job-1", Role: "worker", Dir: r.Cwd, Prompt: "build it", Agent: "fake", Timeout: time.Minute}, nil)
	if exit.Failure != "" || !strings.Contains(exit.ResultText, "all done") {
		t.Fatalf("exit %+v", exit)
	}
	ans := script.Answers(t, r.log, "session/request_permission")
	if len(ans) != 2 || !strings.Contains(string(ans[0].Result), "a1") || !strings.Contains(string(ans[1].Result), "r1") {
		t.Errorf("permission answers %+v", ans)
	}
	if exit.Usage.WallClockMs <= 0 {
		t.Errorf("usage %+v", exit.Usage)
	}
}

// Cancel stops the plan agent's turn; its exit still comes, cancelled.
// The time limit stops it the same way, with its own failure.
func TestPrintRunnerCancelAndTimeout(t *testing.T) {
	waiting := script.Script{Turns: []script.Turn{{Steps: []script.Step{{Text: "working"}, {WaitCancel: true}}}}}
	r, pr := printRig(t, waiting)
	exit := runJob(t, r, pr, provider.PrintJob{ID: "job-c", Dir: r.Cwd, Prompt: "go", Agent: "fake"}, func() {
		time.Sleep(500 * time.Millisecond)
		pr.Cancel("job-c")
	})
	if exit.Failure != provider.FailureCancelled || exit.External {
		t.Errorf("cancelled: %+v", exit)
	}

	r2, pr2 := printRig(t, waiting)
	exit = runJob(t, r2, pr2, provider.PrintJob{ID: "job-t", Dir: r2.Cwd, Prompt: "go", Agent: "fake", Timeout: 300 * time.Millisecond}, nil)
	if !strings.HasPrefix(exit.Failure, "timed out") {
		t.Errorf("time limit: %+v", exit)
	}
}

// A plan agent's failure is external only by ACP's one structured
// error, authentication required, which reaches the exit with its cause,
// so the plan holds the agent instead of spending an attempt. A quota in
// the error's words is the agent's own failure, unless the system's
// network is down when it fails: the runner's plan B makes it the
// network's, held and not counted.
func TestPrintRunnerExternalFailure(t *testing.T) {
	for _, c := range []struct {
		name  string
		err   script.Error
		net   platform.NetState
		cause provider.ExternalCause
	}{
		{"auth required", script.Error{Code: -32000, Message: "Authentication required"}, platform.NetOnline, provider.ExternalCredentials},
		{"quota in words", script.Error{Code: -32603, Message: "RESOURCE_EXHAUSTED: Quota exceeded for quota metric"}, platform.NetOnline, ""},
		{"429 in words, no network", script.Error{Code: -32603, Message: "status 429 Too Many Requests"}, platform.NetOffline, provider.ExternalNetwork},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, script.Script{Answers: map[string]script.Answer{"session/prompt": {Error: &c.err}}})
			pr := r.PrintRunner(r.p, func(o *agentkit.PrintOptions) { o.Network = platform.NewFakeNetwork(c.net) })
			exit := runJob(t, r, pr, provider.PrintJob{ID: "job-q", Dir: r.Cwd, Prompt: "go", Agent: "fake"}, nil)
			if exit.Failure == "" || exit.External != (c.cause != "") || exit.Cause != c.cause || !exit.RetryAt.IsZero() {
				t.Errorf("exit %+v, want cause %q", exit, c.cause)
			}
		})
	}
}

// How a plan agent of the common runner (agentkit.NewPrintRunner) fails is
// decided by what the provider knows: a binary not there is the agent not
// installed; one the system refuses to execute, or an agent that rejects
// the arguments it is given, cannot run, with its own words; an agent that
// exits for no reason it gave, at its start or in its turn, fails on its own,
// neither external nor cannot run.
func TestPrintRunnerLaunchErrorsAndExits(t *testing.T) {
	exit3 := 3
	// A program's name on Windows ends in .exe: without it the file is no
	// program to find.
	badFormat := filepath.Join(t.TempDir(), testbin.ExeName("agent"))
	if err := os.WriteFile(badFormat, []byte("\x00\x01\x02 not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	launch := func(t *testing.T, r *rig, pr *printrun.Runner, id string) error {
		t.Helper()
		err := pr.Launch(provider.PrintJob{ID: id, Dir: r.Cwd, Prompt: "go", Agent: "fake"}, func(e provider.PrintExit) {
			t.Errorf("onExit of a job that did not start: %+v", e)
		})
		if pr.Running(id) {
			t.Error("the job runs")
		}
		return err
	}

	t.Run("binary not there", func(t *testing.T) {
		r, pr := printRig(t, script.Script{})
		r.command = filepath.Join(t.TempDir(), "agent")
		err := launch(t, r, pr, "job-missing")
		if !errors.Is(err, provider.ErrAgentNotInstalled) || errors.Is(err, provider.ErrCannotRun) {
			t.Fatalf("launch: %v, want not installed", err)
		}
	})
	t.Run("not an executable format", func(t *testing.T) {
		r, pr := printRig(t, script.Script{})
		r.command = badFormat
		err := launch(t, r, pr, "job-format")
		var cr *provider.CannotRunError
		var errno syscall.Errno
		if !errors.As(err, &cr) || errors.Is(err, provider.ErrAgentNotInstalled) || !errors.As(err, &errno) || !provider.NotExecutable(errno) || !strings.Contains(cr.Text, errno.Error()) {
			t.Fatalf("launch: %v, want cannot run", err)
		}
	})
	t.Run("arguments rejected", func(t *testing.T) {
		r, pr := printRig(t, script.Script{RejectOption: "--acp"})
		err := launch(t, r, pr, "job-args")
		var cr *provider.CannotRunError
		if !errors.As(err, &cr) || cr.Text != "error: unknown option '--acp'" || cr.Agent != "Fake" {
			t.Fatalf("launch: %v, want cannot run with the agent's line", err)
		}
	})
	t.Run("exit at its start", func(t *testing.T) {
		r, pr := printRig(t, script.Script{Answers: map[string]script.Answer{"initialize": {Exit: &exit3}}})
		err := launch(t, r, pr, "job-start")
		if err == nil || errors.Is(err, provider.ErrCannotRun) || errors.Is(err, provider.ErrAgentNotInstalled) {
			t.Fatalf("launch: %v, want the agent's own failure", err)
		}
	})
	t.Run("exit in its turn", func(t *testing.T) {
		r, pr := printRig(t, script.Script{Answers: map[string]script.Answer{"session/prompt": {Exit: &exit3}}})
		exit := runJob(t, r, pr, provider.PrintJob{ID: "job-turn", Dir: r.Cwd, Prompt: "go", Agent: "fake"}, nil)
		if exit.Failure == "" || exit.External || exit.Cause != "" || exit.CannotRun != nil {
			t.Fatalf("exit %+v, want the agent's own failure", exit)
		}
	})
}

// A plan agent's rule, as an ACP agent gets it (planDecide): its role's
// KoeCode tool is allowed and another refused, a read in its read folder
// allowed and a write there refused, a command with no path allowed; a
// request without the option wanted is cancelled, never left waiting.
func TestPlanDecide(t *testing.T) {
	work, read, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	p := provider.PlanPolicy{Dir: work, ReadDirs: []string{read}, Tools: []string{"mcp__koecode__finish_step"}}
	opts := []protocol.PermissionOption{{OptionID: "a", Kind: protocol.PermissionOptionKindAllowOnce}, {OptionID: "r", Kind: protocol.PermissionOptionKindRejectOnce}}
	for _, c := range []struct {
		name string
		c    permissionCase
		want protocol.PermissionOptionId
	}{
		{"role tool", permissionCase{koecodeTool: "mcp__koecode__finish_step"}, "a"},
		{"other tool", permissionCase{koecodeTool: "mcp__koecode__delete_session"}, "r"},
		{"edit in worktree", permissionCase{kind: protocol.ToolKindEdit, paths: []string{"main.go"}}, "a"},
		{"read in read folder", permissionCase{kind: protocol.ToolKindRead, paths: []string{filepath.Join(read, "spec.md")}}, "a"},
		{"edit in read folder", permissionCase{kind: protocol.ToolKindEdit, paths: []string{filepath.Join(read, "spec.md")}}, "r"},
		{"read elsewhere", permissionCase{kind: protocol.ToolKindRead, paths: []string{filepath.Join(elsewhere, "hosts")}}, "r"},
		{"command", permissionCase{kind: protocol.ToolKindExecute}, "a"},
	} {
		c.c.options = opts
		if got := planDecide(p, c.c); got.option != c.want {
			t.Errorf("%s: %+v, want %s", c.name, got, c.want)
		}
	}
	if got := planDecide(p, permissionCase{kind: protocol.ToolKindExecute}); got.option != "" {
		t.Errorf("no options: %+v", got)
	}
}

// A plan agent that goes silent with no tool running is stopped as
// stalled once the stall limit passed, long before its time limit; one
// whose tool is still running is not, however long it stays silent, and
// only its time limit stops it. The limits count the injected awake
// clock, and the test waits on the session's events and the clock's reads,
// never on a sleep.
func TestPrintRunnerStall(t *testing.T) {
	const stall, limit = 10 * time.Minute, time.Hour
	run := func(t *testing.T, steps []script.Step, handled provider.EventKind, meanwhile func(*providertest.Clock)) provider.PrintExit {
		t.Helper()
		r := newRig(t, script.Script{Turns: []script.Turn{{Steps: steps}}})
		tap, clock := providertest.NewTap(r.p), providertest.NewClock()
		pr := r.PrintRunner(tap, func(o *agentkit.PrintOptions) {
			o.Clock, o.StallLimit, o.Check = clock, stall, time.Millisecond
		})
		seen := tap.Handled(handled)
		exits := make(chan provider.PrintExit, 1)
		if err := pr.Launch(provider.PrintJob{ID: "job-s", Dir: r.Cwd, Prompt: "go", Agent: "fake", Timeout: limit}, func(e provider.PrintExit) { exits <- e }); err != nil {
			t.Fatal(err)
		}
		select {
		case <-seen:
		case e := <-exits:
			t.Fatalf("the job ended before going silent: %+v", e)
		}
		meanwhile(clock)
		e := <-exits
		if pr.Running("job-s") {
			t.Error("the job still runs after its exit")
		}
		return e
	}

	t.Run("silent", func(t *testing.T) {
		exit := run(t, []script.Step{
			{ToolCall: &script.ToolCall{ID: "t1", Kind: "execute", Status: "in_progress"}},
			{ToolUpdate: &script.ToolCall{ID: "t1", Status: "completed"}},
			{WaitCancel: true},
		}, provider.EvToolFinished, func(c *providertest.Clock) { c.Advance(stall + time.Minute) })
		if exit.Failure != "stalled: no answer from the model for 10 min" || exit.External {
			t.Errorf("exit %+v, want stalled", exit)
		}
	})
	t.Run("tool running", func(t *testing.T) {
		exit := run(t, []script.Step{
			{ToolCall: &script.ToolCall{ID: "t1", Kind: "execute", Status: "in_progress"}},
			{WaitCancel: true},
		}, provider.EvToolStarted, func(c *providertest.Clock) {
			c.Advance(2 * stall)
			// Two more reads: the watch read the clock past the stall
			// limit and decided, with the tool still running.
			c.WaitReads(c.Reads() + 2)
			c.Advance(limit)
		})
		if exit.Failure != "timed out after 60 min of work" {
			t.Errorf("exit %+v, want the time limit, not a stall", exit)
		}
	})
}

// A Grok Build plan agent stays in its folder, as every plan agent does,
// with no mode that asks nothing. The script replays what the real Grok
// (1.0.106) sent with the engine as its client: a tool call titled by the
// tool's name whose kind and locations come in an update, its reads and
// writes through fs/read_text_file and fs/write_text_file, a command it
// asks for (with its own option ids) and runs through terminal/create in
// the session's folder. What is outside the worktree is refused: the edit
// it asks for, the write (no file appears) and a command run elsewhere;
// what is inside is allowed, and the turn never waits for a person.
func TestGrokPlanAgentStaysInFolder(t *testing.T) {
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "out.txt")
	grokAsk := func(id, kind string, paths ...string) *script.Request {
		call := map[string]any{"toolCallId": id, "kind": kind, "title": kind}
		var locs []any
		for _, p := range paths {
			locs = append(locs, map[string]string{"path": p})
		}
		if locs != nil {
			call["locations"] = locs
		}
		params, _ := json.Marshal(map[string]any{"toolCall": call, "options": []map[string]string{
			{"optionId": "always-allow", "name": "Yes, and don't ask again", "kind": "allow_always"},
			{"optionId": "allow-once", "name": "Yes, proceed", "kind": "allow_once"},
			{"optionId": "reject-once", "name": "No", "kind": "reject_once"},
		}})
		return &script.Request{Method: "session/request_permission", Params: params}
	}
	write := func(path string) script.Step {
		params, _ := json.Marshal(map[string]string{"path": path, "content": "hi"})
		return script.Step{Request: &script.Request{Method: "fs/write_text_file", Params: params}}
	}
	sc := script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{ToolCall: &script.ToolCall{ID: "w-in", Title: "write", RawInput: json.RawMessage(`{"file_path":"{{cwd}}/inside.txt","content":"hi"}`)}},
		{ToolUpdate: &script.ToolCall{ID: "w-in", Kind: "edit", Paths: []string{"{{cwd}}/inside.txt"}}},
		write("{{cwd}}/inside.txt"),
		{ToolCall: &script.ToolCall{ID: "w-out", Title: "write", RawInput: rawJSON(t, map[string]string{"file_path": outside, "content": "hi"})}},
		{ToolUpdate: &script.ToolCall{ID: "w-out", Kind: "edit", Paths: []string{outside}}},
		{Request: grokAsk("w-out", "edit", outside)},
		write(outside),
		{ToolCall: &script.ToolCall{ID: "sh", Title: "run_terminal_command", Kind: "execute"}},
		{Request: grokAsk("sh", "execute")},
		{Request: &script.Request{Method: "terminal/create", Params: json.RawMessage(`{"command":"true","cwd":"{{cwd}}"}`)}},
		{Request: &script.Request{Method: "terminal/create", Params: rawJSON(t, map[string]string{"command": "true", "cwd": outsideDir})}},
		{Text: "done"},
	}}}}
	r, pr := printRig(t, sc)
	exit := runJob(t, r, pr, provider.PrintJob{ID: "job-grok", Role: "worker", Dir: r.Cwd, Prompt: "build it", Agent: "fake", Timeout: time.Minute}, nil)
	if exit.Failure != "" || !strings.Contains(exit.ResultText, "done") {
		t.Fatalf("exit %+v", exit)
	}
	asks := script.Answers(t, r.log, "session/request_permission")
	if len(asks) != 2 || !strings.Contains(string(asks[0].Result), `"reject-once"`) || !strings.Contains(string(asks[1].Result), `"allow-once"`) {
		t.Errorf("permission answers %+v, want the edit outside refused and the command allowed", asks)
	}
	writes := script.Answers(t, r.log, "fs/write_text_file")
	if len(writes) != 2 || writes[0].Error != nil || writes[1].Error == nil {
		t.Fatalf("fs/write_text_file %+v, want inside written and outside refused", writes)
	}
	if _, err := os.Stat(filepath.Join(r.Cwd, "inside.txt")); err != nil {
		t.Errorf("inside not written: %v", err)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("written outside its folder: %v", err)
	}
	runs := script.Answers(t, r.log, "terminal/create")
	if len(runs) != 2 || runs[0].Error != nil || runs[1].Error == nil {
		t.Errorf("terminal/create %+v, want the worktree's run and the other refused", runs)
	}
}
