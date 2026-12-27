// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_real

package codex

// The provider against the real `codex app-server` (0.175.0, MinVersion)
// with the scripted model (testutil/fakecodex/scriptedmodel, the
// Responses API on a local port, set as the provider of each test's own
// CODEX_HOME): plan mode, approvals answered once, always or rejected,
// several approvals in a row, a project folder reached through a symlink, a
// subagent, cancel and resume, checked against the real server and not
// only its recordings. No model account and no network for the model:
//
//	go test -tags codex_real -run Real -v ./internal/provider/codex/
//
// It needs `codex` ($KOECODE_CODEX_BIN, the PATH or ~/.local/bin/codex);
// without it every test is skipped. The CI only builds and vets it.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	enginesession "koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/scriptedmodel"
	"koecode.ai/engine/internal/testutil/realtests"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// realWait bounds every wait for the real server.
const realWait = 60 * time.Second

// realRig is one session of the provider on the real server, driven by
// providertest.Driver; open opens another with the same server folders
// (a resume).
type realRig struct {
	*providertest.Driver
	model *scriptedmodel.Model
	open  func(agentSessionID string) provider.Session
}

// realOpts adjusts openReal.
type realOpts struct {
	// cwd, when set, is the session's folder instead of work (a symlink to
	// it).
	cwd func(t *testing.T, root, work string) string
	// config, when set, adjusts each session's config before Open.
	config func(*provider.SessionConfig)
}

// openReal opens a session in mode on its own real server, scripted model
// and CODEX_HOME.
func openReal(t *testing.T, mode koewire.PermissionMode, o realOpts) *realRig {
	t.Helper()
	budget := realtests.Start(t)
	bin, err := testutil.CodexBinary()
	if err != nil {
		t.Skipf("no Codex: %v", err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work, home := filepath.Join(root, "work"), filepath.Join(root, "codex-home")
	for _, d := range []string{"state", "work", "codex-home"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	model, url := scriptedmodel.New(t)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(scriptedmodel.ConfigTOML(url)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			for _, l := range model.Log() {
				t.Log("scripted model: " + l)
			}
		}
	})
	cwd := work
	if o.cwd != nil {
		cwd = o.cwd(t, root, work)
	}
	h := host.New(host.Config{Grace: time.Second})
	r := &realRig{Driver: &providertest.Driver{EventLog: providertest.NewEventLog(t, realWait), T: t, Work: work, Wait: realWait, Budget: budget}, model: model}
	n := 0
	r.open = func(agentSessionID string) provider.Session {
		n++
		id := "S" + strconv.Itoa(n)
		owner := host.SessionOwner(id)
		if err := h.Open(owner); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.CloseOwner(context.Background(), owner) })
		p := New(Options{Executable: bin, Shell: "/bin/sh", StartTimeout: realWait, Env: []string{"CODEX_HOME=" + home}})
		sc := provider.SessionConfig{SessionID: id, Name: "Real", Cwd: cwd,
			StateDir: filepath.Join(root, "state"), Spawner: h.For(owner), Model: scriptedmodel.Name, PermissionMode: mode,
			AgentSessionID: agentSessionID}
		if o.config != nil {
			o.config(&sc)
		}
		s, err := p.Open(testutil.Context(t, realWait), sc, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		r.Follow(s)
		return s
	}
	r.S = r.open("")
	r.Next(provider.EvStarted)
	return r
}

// Plan mode is `never` + `read-only`: a command that writes and a file
// change are refused without asking, and nothing is written, not even an
// approval could widen it (OpenCode's plan mode once asked and, when
// allowed, wrote).
func TestRealPlanModeDoesNotWrite(t *testing.T) {
	r := openReal(t, koewire.PermissionModePlan, realOpts{})
	for _, p := range []string{"[bash] Create bash.txt.", "[write] Write hello.txt.", "[escalate] Create escalated.txt."} {
		from := r.Turn(p)
		if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
			t.Errorf("%s: plan mode asked %d permissions: %+v", p, len(asked), asked[0])
		}
		for _, ev := range r.Since(from, provider.EvToolFinished) {
			if ev.Success {
				t.Errorf("%s: %s succeeded in plan mode: %s", p, ev.Tool, ev.Output)
			}
		}
	}
	for _, f := range []string{"bash.txt", "hello.txt", "escalated.txt"} {
		if r.Exists(f) {
			t.Errorf("plan mode wrote %s", f)
		}
	}
	// Each call was tried and refused: what Codex answered the model.
	outputs := 0
	for _, l := range r.model.Log() {
		if strings.Contains(l, "function_call_output") {
			outputs++
			t.Logf("MEASURED plan mode: %s", l)
		}
	}
	if outputs != 3 {
		t.Errorf("%d tool outputs, want 3: %v", outputs, r.model.Log())
	}
}

// In default mode (Codex's Auto preset, the person reviewing) a command
// in the folder runs without asking, and one that asks to leave the
// sandbox is a card; once lets that call run and the next one asks
// again; always (Codex's own execpolicy amendment, the prefix it
// proposes) lets it run and the same command asks no more.
func TestRealCommandOnceAndAlways(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	from := r.Turn("[bash] Create bash.txt.")
	if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
		t.Fatalf("a command in the folder asked: %+v", asked[0])
	}
	if !r.Exists("bash.txt") {
		t.Fatalf("bash.txt not written: %s", r.Kinds())
	}
	for i, always := range []bool{false, true} {
		from := r.Mark()
		r.Prompt("[escalated touch escalated.txt]")
		asked := r.Next(provider.EvPermissionRequested)
		if asked.Tool != ToolCommand || !strings.Contains(asked.Permission.Text, "touch escalated.txt") || !asked.AllowAlways {
			t.Fatalf("#%d permission %+v", i, asked)
		}
		r.Answer(asked, true, always)
		r.Next(provider.EvProcessingFinished)
		if !r.Ran(from, ToolCommand) || !r.Exists("escalated.txt") {
			t.Fatalf("#%d the command did not run: %s", i, r.Kinds())
		}
		_ = os.Remove(filepath.Join(r.Work, "escalated.txt"))
	}
	from = r.Mark()
	r.Prompt("[escalated touch escalated.txt]")
	r.NextOf(func(ev provider.Event) bool {
		if ev.Kind == provider.EvPermissionRequested {
			t.Errorf("asked again after always: %q", ev.Permission.Text)
			r.Answer(ev, true, false)
		}
		return ev.Kind == provider.EvProcessingFinished
	})
	if !r.Ran(from, ToolCommand) || !r.Exists("escalated.txt") {
		t.Errorf("after always the command did not run: %s", r.Kinds())
	}
}

// outsideFile is a file outside Codex's sandbox: in a folder of the user's
// cache folder, removed after the test. Not next to the session's folder:
// the workspace-write sandbox also writes in $TMPDIR and /tmp without
// asking (measured with 0.167.2).
func (r *realRig) outsideFile(name string) string {
	r.T.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		r.T.Skipf("no cache folder: %v", err)
	}
	dir, err := os.MkdirTemp(cache, "koecode-codex-real-")
	if err != nil {
		r.T.Fatal(err)
	}
	r.T.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, name)
}

// A file change outside the folder in default mode asks; allowed, it is
// written.
func TestRealFileChangeAllowed(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	out := r.outsideFile("hello.txt")
	from := r.Mark()
	r.Prompt("[write-to " + out + "]")
	asked := r.Next(provider.EvPermissionRequested)
	if asked.Tool != ToolFileChange {
		t.Fatalf("permission %+v", asked)
	}
	r.Answer(asked, true, false)
	r.Next(provider.EvProcessingFinished)
	if _, err := os.Stat(out); err != nil || !r.Ran(from, ToolFileChange) {
		t.Errorf("%s not written (%v): %s", out, err, r.Kinds())
	}
}

// A rejected command and a rejected file change do not run, their tools
// do not succeed, the turn ends and the session takes the next prompt.
func TestRealPermissionReject(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	out := r.outsideFile("hello.txt")
	for _, c := range []struct{ prompt, tool, file string }{
		{"[escalated touch escalated.txt]", ToolCommand, filepath.Join(r.Work, "escalated.txt")},
		{"[write-to " + out + "]", ToolFileChange, out},
	} {
		from := r.Mark()
		r.Prompt(c.prompt)
		asked := r.Next(provider.EvPermissionRequested)
		if asked.Tool != c.tool {
			t.Fatalf("permission %+v", asked)
		}
		r.Answer(asked, false, false)
		r.Next(provider.EvProcessingFinished)
		if _, err := os.Stat(c.file); err == nil {
			t.Errorf("%s written although rejected", c.file)
		}
		if r.Ran(from, c.tool) {
			t.Errorf("%s succeeded although rejected", c.tool)
		}
	}
	from := r.Turn("[text] Say hello.")
	if len(r.Since(from, provider.EvResponse)) == 0 {
		t.Errorf("no reply after the rejections: %s", r.Kinds())
	}
}

// Several approvals in a row: two escalations in one answer ask one after
// the other, each is shown and answered, and both run.
func TestRealSeveralApprovals(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	from := r.Mark()
	r.Prompt("[escalated2] Create two files.")
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		asked := r.Next(provider.EvPermissionRequested)
		if asked.Tool != ToolCommand || seen[asked.ToolUseID] {
			t.Fatalf("#%d permission %+v", i, asked)
		}
		seen[asked.ToolUseID] = true
		r.Answer(asked, true, false)
	}
	r.Next(provider.EvProcessingFinished)
	if !r.Exists("one.txt") || !r.Exists("two.txt") {
		t.Errorf("both commands did not run: %s", r.Kinds())
	}
	if n := len(r.Since(from, provider.EvPermissionRequested)); n != 2 {
		t.Errorf("%d approvals, want 2", n)
	}
}

// A command that asks to leave the sandbox (require_escalated) in autoMode
// goes to Codex's own reviewer, not to the session: no card. The scripted reviewer allows it (it reaches no URL)
// and it runs; the review is one more call to the model.
func TestRealEscalation(t *testing.T) {
	r := openReal(t, provider.PermissionModeAuto, realOpts{})
	from := r.Turn("[escalate] Create escalated.txt.")
	if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
		t.Errorf("the escalation asked: %+v", asked[0])
	}
	if !r.Exists("escalated.txt") || !r.Ran(from, ToolCommand) {
		t.Errorf("the escalated command did not run: %s", r.Kinds())
	}
	reviewed := false
	for _, l := range r.model.Log() {
		reviewed = reviewed || strings.Contains(l, "request action you are assessing")
	}
	if !reviewed {
		t.Errorf("Codex's reviewer was not asked: %v", r.model.Log())
	}
}

// The same escalation in acceptEdits (a saved session's, run as default)
// goes to the person, not to Codex's reviewer: a card, and rejected it does
// not run.
func TestRealEscalationAcceptEdits(t *testing.T) {
	r := openReal(t, koewire.PermissionModeAcceptEdits, realOpts{})
	r.Prompt("[escalate] Create escalated.txt.")
	asked := r.Next(provider.EvPermissionRequested)
	if asked.Tool != ToolCommand {
		t.Fatalf("permission %+v", asked)
	}
	r.Answer(asked, false, false)
	r.Next(provider.EvProcessingFinished)
	if r.Exists("escalated.txt") {
		t.Error("escalated.txt written although rejected")
	}
	for _, l := range r.model.Log() {
		if strings.Contains(l, "request action you are assessing") {
			t.Errorf("Codex's reviewer was asked in acceptEdits")
		}
	}
}

// A project folder reached through a symlink ($TMPDIR on
// macOS is one). The engine gives Codex the folder's real path
// (session.RealPath, Manager.sessionConfig): with it, in acceptEdits mode
// a file change and a command that write inside the project run without
// asking. Given the link itself, Codex 0.167.2 asks for the file change
// (its sandbox's writable root is the link, the patch's path the real
// file): measured and logged, it is why the engine resolves the folder.
func TestRealSymlinkProject(t *testing.T) {
	realtests.Start(t)
	link := func(resolve bool) func(t *testing.T, root, work string) string {
		return func(t *testing.T, root, work string) string {
			l := filepath.Join(root, "link")
			if err := os.Symlink(work, l); err != nil {
				t.Fatal(err)
			}
			if resolve {
				return enginesession.RealPath(l)
			}
			return l
		}
	}
	t.Run("engine", func(t *testing.T) {
		r := openReal(t, koewire.PermissionModeAcceptEdits, realOpts{cwd: link(true)})
		for _, p := range []string{"[write] Write hello.txt.", "[run touch linked.txt]"} {
			from := r.Turn(p)
			if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
				t.Errorf("%s: asked: %+v", p, asked[0])
			}
		}
		for _, f := range []string{"hello.txt", "linked.txt"} {
			if !r.Exists(f) {
				t.Errorf("%s not written: %s", f, r.Kinds())
			}
		}
	})
	t.Run("raw link", func(t *testing.T) {
		r := openReal(t, koewire.PermissionModeAcceptEdits, realOpts{cwd: link(false)})
		for _, p := range []string{"[write] Write hello.txt.", "[run touch linked.txt]"} {
			from := r.Mark()
			r.Prompt(p)
			r.NextOf(func(ev provider.Event) bool {
				if ev.Kind == provider.EvPermissionRequested {
					t.Logf("MEASURED raw link: %s asks %s %q", p, ev.Tool, ev.Permission.Text)
					r.Answer(ev, true, false)
				}
				return ev.Kind == provider.EvProcessingFinished
			})
			t.Logf("MEASURED raw link: %s: %d approvals, tool succeeded %v", p, len(r.Since(from, provider.EvPermissionRequested)),
				r.Ran(from, ToolFileChange) || r.Ran(from, ToolCommand))
		}
		t.Logf("MEASURED raw link: hello.txt written %v, linked.txt written %v", r.Exists("hello.txt"), r.Exists("linked.txt"))
		for _, l := range r.model.Log() {
			if strings.Contains(l, "function_call_output") {
				t.Logf("MEASURED raw link: %s", l)
			}
		}
	})
}

// A subagent (multi_agent_v1.spawn_agent) starts and stops as one.
func TestRealSubagent(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	from := r.Turn("[task] Delegate a greeting.")
	started := r.Since(from, provider.EvSubagentStarted)
	if len(started) != 1 || started[0].SubagentID == "" {
		t.Fatalf("subagents started: %+v (%s)", started, r.Kinds())
	}
	stopped := r.Since(from, provider.EvSubagentStopped)
	if len(stopped) == 0 {
		// The child may end after the parent's turn.
		stopped = []provider.Event{r.Next(provider.EvSubagentStopped)}
	}
	if stopped[0].SubagentID != started[0].SubagentID {
		t.Errorf("subagent stopped: %+v, started %+v", stopped, started)
	}
	testutil.Eventually(t, "the subagent's model call", realWait, func() bool { return r.model.Calls() >= 3 })
}

// Cancel in the middle of a long answer ends the turn as interrupted; the
// next prompt gets its answer.
func TestRealCancel(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	r.Prompt("[slow] Write a long answer.")
	r.Next(provider.EvProcessingStarted)
	time.Sleep(time.Second)
	start := time.Now()
	if err := r.S.Cancel(testutil.Context(t, realWait)); err != nil {
		t.Fatal(err)
	}
	r.Next(provider.EvTurnInterrupted)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("cancel took %s", d)
	}
	from := r.Turn("[text] Say hello.")
	ok := false
	for _, ev := range r.Since(from, provider.EvResponse) {
		ok = ok || strings.Contains(ev.Text, "streams in pieces")
	}
	if !ok {
		t.Errorf("no answer after the cancel: %s", r.Kinds())
	}
}

// Resume: a new server resumes the thread of a closed session, its history
// has the earlier turn, and it answers the next prompt.
func TestRealResume(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	r.Turn("[text] Say hello.")
	thread := r.S.AgentSessionID()
	if thread == "" {
		t.Fatal("no thread")
	}
	if err := r.S.Close(); err != nil {
		t.Fatal(err)
	}
	r.S = r.open(thread)
	started := r.Next(provider.EvStarted)
	if started.AgentSessionID != thread || started.Source != provider.SourceResume {
		t.Fatalf("resumed %+v, want thread %s", started, thread)
	}
	items, err := r.S.History(testutil.Context(t, realWait))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(items)
	if !strings.Contains(string(b), "Say hello.") || !strings.Contains(string(b), "streams in pieces") {
		t.Errorf("history of the resumed thread: %s", b)
	}
	from := r.Turn("[text] Say hello again.")
	if len(r.Since(from, provider.EvResponse)) == 0 {
		t.Errorf("no answer after resume: %s", r.Kinds())
	}
}

// TestRealReplyWhole: the real server streams the scripted model's answer
// of two sentences in chunks; it reaches the session as one reply, whole,
// before the turn's end, under the id the history gives it.
func TestRealReplyWhole(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	r.WholeReply(r.Turn("[text] Say hello."), sm.TextReply())
}
