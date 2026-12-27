// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build opencode_real

package opencode

// The provider against the real `opencode serve` (2.5.1 or newer, as the recordings)
// with the scripted model (testutil/fakeopencode/scriptedmodel): what the
// engine does with plan mode, permissions answered once, always or
// rejected, questions, a subagent, /compact, /clear and a cut event
// stream, checked against the real server and not only its recordings. No
// model account and no network for the model:
//
//	go test -tags opencode_real -run Real -v ./internal/provider/opencode/
//
// It needs `opencode` ($KOECODE_OPENCODE_BIN, the PATH or
// ~/.opencode/bin/opencode); without it every test is skipped.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/scriptedmodel"
	"koecode.ai/engine/internal/testutil/realtests"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/testutil/stdiomcp"
	"koecode.ai/engine/internal/wire/koewire"
	koewiretexts "koecode.ai/engine/internal/wire/koewire/texts"
)

// realWait bounds every wait for the real server.
const realWait = 60 * time.Second

// realRig is one session of the provider on the real server, driven by
// providertest.Driver.
type realRig struct {
	*providertest.Driver
}

// openReal opens a session in mode on its own real server, scripted model
// and XDG folders. prep, when set, adjusts the provider before Open, and
// adjust the session's config.
func openReal(t *testing.T, mode koewire.PermissionMode, prep func(*Provider), adjust ...func(*provider.SessionConfig)) *realRig {
	t.Helper()
	budget := realtests.Start(t)
	bin, err := testutil.OpenCodeBinary()
	if err != nil {
		t.Skipf("no OpenCode: %v", err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work")
	for _, d := range []string{"data", "config/opencode", "cache", "xdgstate", "state", "work"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_, modelURL := scriptedmodel.New(t, work)
	cfg, _ := json.Marshal(map[string]any{"provider": scriptedmodel.ProviderConfig(modelURL), "small_model": scriptedmodel.FullID})
	if err := os.WriteFile(filepath.Join(root, "config", "opencode", "opencode.json"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	h := host.New(host.Config{Grace: time.Second})
	owner := host.SessionOwner("S1")
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.CloseOwner(context.Background(), owner) })
	p := New(Options{Executable: bin, Shell: "/bin/sh", StartTimeout: realWait, Env: []string{
		"XDG_DATA_HOME=" + filepath.Join(root, "data"), "XDG_CONFIG_HOME=" + filepath.Join(root, "config"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"), "XDG_STATE_HOME=" + filepath.Join(root, "xdgstate"),
	}})
	if prep != nil {
		prep(p)
	}
	sc := provider.SessionConfig{SessionID: "S1", Name: "Real", Cwd: work,
		StateDir: filepath.Join(root, "state"), Spawner: h.For(owner), Model: scriptedmodel.FullID, PermissionMode: mode}
	for _, f := range adjust {
		f(&sc)
	}
	ps, err := p.Open(testutil.Context(t, realWait), sc, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ps.Close() })
	r := &realRig{Driver: providertest.NewDriver(t, ps, work, realWait)}
	r.Budget = budget
	r.Next(provider.EvStarted)
	return r
}

// Plan mode is OpenCode's plan agent with edits denied: a write is refused
// without asking, and nothing is written. With the config's `edit: ask`
// the agent asked, and wrote once allowed.
func TestRealPlanModeDoesNotWrite(t *testing.T) {
	r := openReal(t, koewire.PermissionModePlan, nil)
	from := r.Turn("[write] Write hello.txt.")
	if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
		t.Errorf("plan mode asked %d permissions: %+v", len(asked), asked[0])
	}
	if r.Exists("hello.txt") {
		t.Error("plan mode wrote hello.txt")
	}
	for _, ev := range r.Since(from, provider.EvToolFinished) {
		if ev.Tool == "write" && ev.Success {
			t.Errorf("the write succeeded in plan mode: %s", ev.Output)
		}
	}
}

// shell in default mode asks; once lets that call run and the next one
// asks again; always lets it run and the next asks no more.
func TestRealBashOnceAndAlways(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, nil)
	for i, always := range []bool{false, true} {
		from := r.Mark()
		r.Prompt("[bash] Print hi.")
		asked := r.Next(provider.EvPermissionRequested)
		if asked.Tool != "shell" || !strings.Contains(asked.Permission.Text, "echo hi") || !asked.AllowAlways {
			t.Fatalf("#%d permission %+v", i, asked)
		}
		r.Answer(asked, true, always)
		r.Next(provider.EvProcessingFinished)
		ok := false
		for _, ev := range r.Since(from, provider.EvToolFinished) {
			ok = ok || (ev.Tool == "shell" && ev.Success && strings.Contains(string(ev.Output), "hi"))
		}
		if !ok {
			t.Fatalf("#%d the command did not run: %s", i, r.Kinds())
		}
	}
	from := r.Turn("[bash] Print hi again.")
	if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
		t.Errorf("asked again after always: %+v", asked[0])
	}
	if ran := r.Since(from, provider.EvToolFinished); len(ran) != 1 || !ran[0].Success {
		t.Errorf("after always: %+v", ran)
	}
}

// A rejected write is not written, its tool ends in error, the turn is
// interrupted and the session takes the next prompt.
func TestRealPermissionReject(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, nil)
	from := r.Mark()
	r.Prompt("[write] Write hello.txt.")
	asked := r.Next(provider.EvPermissionRequested)
	if asked.Tool != "write" || asked.Permission.Text != "hello.txt" {
		t.Fatalf("permission %+v", asked)
	}
	// A rejected permission interrupts OpenCode 2's execution.
	r.Answer(asked, false, false)
	r.Next(provider.EvTurnInterrupted)
	if r.Exists("hello.txt") {
		t.Error("written although rejected")
	}
	for _, ev := range r.Since(from, provider.EvToolFinished) {
		if ev.Success {
			t.Errorf("tool %s succeeded although rejected", ev.Tool)
		}
	}
	from = r.Turn("[text] Say hello.")
	if len(r.Since(from, provider.EvProcessingStarted)) == 0 {
		t.Errorf("the next prompt did not run: %s", r.Kinds())
	}
}

// A question is shown with its options; the chosen one goes back and the
// tool completes with it. A second one, refused, interrupts its turn.
func TestRealQuestion(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, nil)
	from := r.Mark()
	r.Prompt("[question] Ask my color.")
	asked := r.Next(provider.EvPermissionRequested)
	q := asked.Question
	if q == nil || len(q.Questions) != 1 || len(q.Questions[0].Options) != 2 || q.Questions[0].Options[1].Label != "Blue" {
		t.Fatalf("question %+v", asked)
	}
	if err := r.S.AnswerQuestion(testutil.Context(t, realWait), provider.QuestionAnswer{Option: 1, ToolUseID: asked.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	r.Next(provider.EvProcessingFinished)
	ok := false
	for _, ev := range r.Since(from, provider.EvToolFinished) {
		ok = ok || (ev.Tool == "question" && ev.Success && strings.Contains(string(ev.Output), "Blue"))
	}
	if !ok {
		t.Errorf("the answer did not reach the tool: %s", r.Kinds())
	}

	from = r.Mark()
	r.Prompt("[question] Ask again.")
	asked = r.Next(provider.EvPermissionRequested)
	r.Answer(asked, false, false)
	r.Next(provider.EvTurnInterrupted)
	for _, ev := range r.Since(from, provider.EvToolFinished) {
		if ev.Tool == "question" && ev.Success {
			t.Errorf("a refused question succeeded: %s", ev.Output)
		}
	}
}

// A subagent (the subagent tool) starts and stops as one, and its turn
// ends.
func TestRealSubagent(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, nil)
	from := r.Turn("[task] Delegate a greeting.")
	started := r.Since(from, provider.EvSubagentStarted)
	stopped := r.Since(from, provider.EvSubagentStopped)
	if len(started) != 1 || started[0].SubagentID == "" || started[0].Source != "general" {
		t.Fatalf("subagents started: %+v (%s)", started, r.Kinds())
	}
	if len(stopped) != 1 || stopped[0].SubagentID != started[0].SubagentID {
		t.Errorf("subagents stopped: %+v", stopped)
	}
	ok := false
	for _, ev := range r.Since(from, provider.EvToolFinished) {
		ok = ok || (ev.Tool == "subagent" && ev.Success)
	}
	if !ok {
		t.Errorf("the task tool did not finish: %s", r.Kinds())
	}
}

// /compact summarizes with the model of the last reply: compacting starts
// and finishes, and the session takes the next prompt.
func TestRealCompact(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, nil)
	r.Turn("[text] Say hello.")
	from := r.Mark()
	r.Prompt("/compact")
	r.Next(provider.EvCompactingStarted)
	r.Next(provider.EvCompactingFinished)
	r.Next(provider.EvProcessingFinished) // the compaction's own idle
	if failed := r.Since(from, provider.EvFailed); len(failed) != 0 {
		t.Fatalf("compaction failed: %+v", failed)
	}
	from = r.Turn("[text] Say hello again.")
	if len(r.Since(from, provider.EvProcessingStarted)) == 0 {
		t.Errorf("no turn after /compact: %s", r.Kinds())
	}
}

// /clear starts another OpenCode session on the same server: the old
// conversation ends, the new one starts (source clear) and its history
// has only what came after.
func TestRealClear(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, nil)
	r.Turn("[text] Say hello.")
	old := r.S.AgentSessionID()
	r.Prompt("/clear")
	ended := r.Next(provider.EvEnded)
	started := r.Next(provider.EvStarted)
	if ended.AgentSessionID != old || started.Source != provider.SourceClear || started.AgentSessionID == "" || started.AgentSessionID == old {
		t.Fatalf("ended %+v, started %+v", ended, started)
	}
	r.Turn("[text] Say hello in the new one.")
	items, err := r.S.History(testutil.Context(t, realWait))
	if err != nil {
		t.Fatal(err)
	}
	var users []string
	for _, it := range items {
		if it.User != nil {
			users = append(users, it.User.Text)
		}
	}
	if len(users) != 1 || !strings.Contains(users[0], "in the new one") {
		t.Errorf("history after /clear: %q", users)
	}
}

// cutter hands out the server's event streams and closes them on demand,
// as a dropped connection would.
type cutter struct {
	base http.RoundTripper

	mu      sync.Mutex
	streams []io.Closer
}

func (c *cutter) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(req)
	if err == nil && strings.HasSuffix(req.URL.Path, "/event") {
		c.mu.Lock()
		c.streams = append(c.streams, resp.Body)
		c.mu.Unlock()
	}
	return resp, err
}

func (c *cutter) cut() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(c.streams)
	for _, s := range c.streams {
		_ = s.Close()
	}
	c.streams = nil
	return n
}

// A cut event stream with a permission open is the lost connection the
// engine never reopens: the turn fails
// with agent_server_disconnected naming OpenCode and the session ends.
func TestRealEventStreamCut(t *testing.T) {
	c := &cutter{}
	r := openReal(t, koewire.PermissionModeDefault, func(p *Provider) {
		c.base = p.http.Transport
		p.http = &http.Client{Transport: c}
	})
	r.Prompt("[bash] Print hi.")
	r.Next(provider.EvPermissionRequested)
	if n := c.cut(); n == 0 {
		t.Fatal("no event stream to cut")
	}
	if failed := r.Next(provider.EvFailed); failed.Error.Code != koewiretexts.CodeAgentServerDisconnected || failed.Error.Args["agent"] != Name {
		t.Fatalf("after the cut %+v", failed)
	}
	select {
	case <-r.S.Done():
	case <-time.After(realWait):
		t.Fatal("the session did not end after the cut")
	}
}

// envRealMCP makes the test binary a stdio MCP server named koecode with
// three of the engine's tools, delete_session, list_tasks and
// start_process, instead of
// running the tests: the sessions of TestRealKoeCodeAskTools load it as
// the engine's `koecode mcp`.
const envRealMCP = "KOECODE_TEST_OPENCODE_MCP"

func init() {
	if os.Getenv(envRealMCP) != "" {
		serveRealMCP()
		os.Exit(0)
	}
}

func serveRealMCP() {
	var tools []stdiomcp.Tool
	for _, name := range []string{"delete_session", "list_tasks", "start_process"} {
		tools = append(tools, stdiomcp.Tool{Name: name, Description: name,
			Schema: map[string]any{"type": "object", "properties": map[string]any{"session": map[string]any{"type": "string"}}}})
	}
	stdiomcp.Server{Name: "koecode-test", Tools: tools}.Serve(os.Stdin, os.Stdout)
}

// The KoeCode tools follow Claude Code's list by name in the real server:
// list_tasks (read-only) runs without asking in every mode; outside
// bypassPermissions start_process (not on the list) asks, Koe too, by the
// koecode_* rule; delete_session (a tool with effect) asks a session that
// is not Koe in every mode, bypassPermissions too, and Koe but in
// bypassPermissions. OpenCode runs an MCP tool with no permission rule
// without asking, so each of these is a rule.
func TestRealKoeCodeAskTools(t *testing.T) {
	realtests.Start(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		mode koewire.PermissionMode
		koe  bool
	}{{koewire.PermissionModeDefault, false}, {koewire.PermissionModeBypassPermissions, false}, {koewire.PermissionModeDefault, true}, {koewire.PermissionModeBypassPermissions, true}} {
		t.Run(fmt.Sprintf("%s/koe=%v", c.mode, c.koe), func(t *testing.T) {
			r := openReal(t, c.mode, nil, func(sc *provider.SessionConfig) {
				sc.Orchestrator = c.koe
				sc.KoeCodeMCP = &provider.MCPServer{Command: exe, Env: map[string]string{envRealMCP: "1"}}
			})
			bypass := c.mode == koewire.PermissionModeBypassPermissions
			for _, tc := range []struct {
				prompt, tool string
				asks         bool
			}{
				{"[list-tasks] List the tasks.", "list_tasks", false},
				{"[start-process] Start web.", "start_process", !bypass},
				{"[delete-session] Delete the session Other.", "delete_session", !(c.koe && bypass)},
			} {
				from := r.Mark()
				r.Prompt(tc.prompt)
				if tc.asks {
					asked := r.Next(provider.EvPermissionRequested)
					if asked.Tool != "koecode_"+tc.tool {
						t.Fatalf("%s: permission %+v", tc.tool, asked)
					}
					r.Answer(asked, true, false)
				}
				r.Next(provider.EvProcessingFinished)
				if asked := r.Since(from, provider.EvPermissionRequested); !tc.asks && len(asked) != 0 {
					t.Fatalf("asked before %s: %+v", tc.tool, asked[0])
				}
				if ran := r.Since(from, provider.EvToolFinished); len(ran) != 1 || !ran[0].Success || !strings.Contains(string(ran[0].Output), "done: "+tc.tool) {
					t.Fatalf("%s: %+v", tc.tool, ran)
				}
			}
		})
	}
}

// In bypassPermissions OpenCode allows everything: a command and an edit
// run without a card.
func TestRealBypassAsksNothing(t *testing.T) {
	r := openReal(t, koewire.PermissionModeBypassPermissions, nil)
	from := r.Turn("[bash] Print hi.")
	r.Turn("[write] Write hello.txt.")
	if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
		t.Fatalf("asked %+v", asked[0])
	}
	if !r.Exists("hello.txt") {
		t.Error("hello.txt not written")
	}
}

// TestRealReplyWhole: the real server streams the scripted model's answer
// of two sentences in chunks; it reaches the session as one reply, whole,
// before the turn's end, under the id the history gives it.
func TestRealReplyWhole(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, nil)
	r.WholeReply(r.Turn("[text] Say hello."), sm.TextReply())
}
