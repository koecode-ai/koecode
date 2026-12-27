// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// serveToEnd runs another `koecode serve` on data with the hooks of the
// first engine and args, and returns its exit code and output. One
// that starts instead of failing is stopped and fails the test.
func (r *serveRun) serveToEnd(t *testing.T, data string, args ...string) (int, string) {
	t.Helper()
	hooks := *r.hooks.serve
	stop := make(chan struct{})
	hooks.stop, hooks.ready = stop, nil
	cli := r.hooks
	cli.serve = &hooks
	// An address of its own is tried only with connections from the local
	// network on.
	turnOnLocalNetwork(t, data)
	var out lockedBuffer
	done := make(chan int, 1)
	go func() {
		env := &cliEnv{hooks: cli, stdin: strings.NewReader(""), stdout: &out, stderr: &out}
		done <- dispatch(env, append([]string{"serve", "--data-dir", data, "--name", "otro-motor"}, args...))
	}()
	select {
	case code := <-done:
		return code, out.String()
	case <-time.After(20 * time.Second):
		close(stop)
		<-done
		t.Fatalf("the second serve started:\n%s", out.String())
		return 0, ""
	}
}

// A second engine on the same data does not start, even on a socket of
// its own the first does not answer on: it would end the first one's
// agents as left over by an earlier run. The first keeps running.
func TestServeRefusesASecondEngineOnTheSameData(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, nil)
	c := r.dialKoeWire(t)
	proj := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: cwd})).Project
	id := rpctest.Decode[koewire.SessionCreateResult](t, c.Call(koewire.MethodSessionCreate,
		&koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("una")})).Session.ID
	waitState(t, r, id, "ready")

	other := filepath.Join(testutil.SocketDir(t), "other", SocketName)
	code, out := r.serveToEnd(t, data, "--socket", other, "--listen", "127.0.0.1:0")
	if code != 1 || !strings.Contains(out, "another engine is already running on "+data) {
		t.Fatalf("second serve ended with %d:\n%s", code, out)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("the second serve left its socket: %v", err)
	}
	if !slices.Contains(r.engine.mgr.Running(), id) {
		t.Fatal("the first engine's session stopped")
	}
	waitState(t, r, id, "ready")
	c.Close()

	// The lock goes with the engine: the next start on the data works.
	r.stopServe(t)
	startServeAt(t, data, cwd, script.Script{}, nil)
}

// A start whose TCP port is taken fails before it relaunches the plans'
// agents: the step whose agent the last stop cut off is still at work, not
// closed and its relaunch unspent, and the next start that can listen gives
// it its agent again.
func TestServeBusyPortFailsBeforeRelaunchingAgents(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	worktrees := filepath.Join(dir, "worktrees")
	data := t.TempDir()
	planRepo(t, repo)
	out := filepath.Join(dir, "agents-mcp.jsonl")
	logAgentCalls(t, out)
	marker := filepath.Join(dir, "first-agent-working")
	sc := script.Script{PrintMode: &script.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []script.PrintCase{
			{When: []string{"Do step #1 «Uno»", "You are not the first agent of this step"}, Script: stepDone(out, "fin.txt", "fin\n")},
			{When: []string{"Do step #1 «Uno»"}, Script: script.PrintScript{Steps: []script.PrintStep{
				{Write: &script.PrintWrite{Path: "{{cwd}}/mitad.txt", Text: "a medias\n"}},
				{Write: &script.PrintWrite{Path: marker, Text: "{{pid}}\n"}},
				{SleepMS: 120_000},
			}}},
		},
	}}
	edit := planRunEnv(t, data, worktrees, sc)
	r := startServeAt(t, data, repo, script.Script{}, edit)
	c := r.dialKoeWire(t)
	plan := stepPlanOf(t, r, c, repo, []plans.StepInput{{Title: "Uno", Brief: "Escribe mitad.txt y fin.txt."}})
	rpctest.Decode[koewire.PlanStartResult](t, c.Call(koewire.MethodPlanStart, &koewire.PlanStartParams{PlanID: plan.ID}))
	testutil.Eventually(t, "the first agent at work", 30*time.Second, func() bool {
		_, err := os.Stat(marker)
		return err == nil
	})
	r.stopServe(t)

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	sock := filepath.Join(testutil.SocketDir(t), "busy", SocketName)
	code, stderr := r.serveToEnd(t, data, "--socket", sock, "--listen", busy.Addr().String())
	if code != 1 || !strings.Contains(stderr, addrInUse(t)) {
		t.Fatalf("serve on a busy port ended with %d:\n%s", code, stderr)
	}
	if s := stepByNumber(t, readPlanRecord(t, data, plan.ID), 1); s.StartedAt == nil || s.FinishedAt != nil || s.Stop != nil || s.Relaunched != nil {
		t.Fatalf("the failed start acted on the step: %s", jsonOf(s))
	}

	r = startServeAt(t, data, repo, script.Script{}, edit)
	c = r.dialKoeWire(t)
	plan = waitPlanStatus(t, c, plan.ID, koewire.PlanStatusCompleted, 60*time.Second)
	if s := stepByNumber(t, plan, 1); s.Relaunched != nil {
		t.Fatalf("the restarts spent the step's relaunch: %s", jsonOf(s))
	}
}

// The engine's log is started anew, the old one kept as engine.log.1, when
// it reached engineLogMaxBytes; a smaller one is appended to.
func TestEngineLogRotatesBySize(t *testing.T) {
	state := t.TempDir()
	write := func(text string) string {
		t.Helper()
		f, path, err := openEngineLog(state)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
		return path
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	path := write("uno\n")
	write("dos\n")
	if got := read(path); got != "uno\ndos\n" {
		t.Fatalf("a small log not appended to: %q", got)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf("a small log rotated: %v", err)
	}

	// Full: the next open starts a new one.
	big := strings.Repeat("x", engineLogMaxBytes)
	write(big)
	write("tres\n")
	if got := read(path); got != "tres\n" {
		t.Fatalf("not started anew: %d bytes", len(got))
	}
	if got := read(path + ".1"); !strings.HasPrefix(got, "uno\ndos\n") || !strings.HasSuffix(got, big) {
		t.Fatalf("the old log not kept as engine.log.1 (%d bytes)", len(got))
	}
	private.Check(t, path)

	// Full again: it replaces the one before.
	write(big)
	write("cuatro\n")
	if got := read(path); got != "cuatro\n" {
		t.Fatalf("not started anew: %d bytes", len(got))
	}
	if got := read(path + ".1"); got != "tres\n"+big {
		t.Fatalf("engine.log.1 not the previous log (%d bytes)", len(got))
	}
}
