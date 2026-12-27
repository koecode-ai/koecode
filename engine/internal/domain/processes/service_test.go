// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/busrec"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

const testTimeout = 15 * time.Second

var rpcCode = rpc.Code

// fakeProjects is the engine's projects.
type fakeProjects map[string]koewire.Project

func (f fakeProjects) Project(id string) (koewire.Project, bool) {
	p, ok := f[id]
	return p, ok
}

func (f fakeProjects) Projects() []koewire.Project {
	out := make([]koewire.Project, 0, len(f))
	for _, p := range f {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b koewire.Project) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// recorder keeps what the service publishes.
type recorder struct{ busrec.Recorder }

// upserts are the process.upsert of id, in order.
func (r *recorder) upserts(id string) []koewire.ProjectProcess {
	var out []koewire.ProjectProcess
	for _, ev := range r.All() {
		if u, ok := ev.Frame.(*koewire.ProcessUpsert); ok && u.Process.ID == id {
			out = append(out, u.Process)
		}
	}
	return out
}

// waitState waits for a process.upsert of id in state.
func (r *recorder) waitState(t *testing.T, id string, state koewire.ProjectProcessState) koewire.ProjectProcess {
	t.Helper()
	var got koewire.ProjectProcess
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("process %s's states: %v", id, statesOf(r.upserts(id)))
		}
	})
	testutil.Eventually(t, "process "+id+" "+string(state), testTimeout, func() bool {
		for _, p := range r.upserts(id) {
			if p.State == state {
				got = p
				return true
			}
		}
		return false
	})
	return got
}

type harness struct {
	s     *Service
	pub   *recorder
	host  *host.Host
	root  string
	state string
}

// newHarness is a service with project projA (rooted in a temporary
// folder) and projB (without a root), running testshell.Path in a clean home.
func newHarness(t *testing.T, edit func(*Deps)) *harness {
	t.Helper()
	state := t.TempDir()
	h, err := host.OpenDir(state, host.Config{Grace: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	home := t.TempDir()
	pub := &recorder{}
	deps := Deps{
		Dir:  filepath.Join(t.TempDir(), DirName),
		Host: h,
		Projects: fakeProjects{
			projA: {ID: projA, Name: "Proyecto A", RootDirectory: &root},
			projB: {ID: projB, Name: "Proyecto B"},
		},
		Publisher:   pub,
		Env:         testshell.Env(home),
		Shell:       testshell.Path(),
		StopTimeout: time.Second,
	}
	if edit != nil {
		edit(&deps)
	}
	s, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, o := range []host.Owner{host.ProjectOwner(projA), host.ProjectOwner(projB)} {
			_ = h.CloseOwner(context.Background(), o)
		}
	})
	return &harness{s: s, pub: pub, host: h, root: root, state: state}
}

func (h *harness) define(t *testing.T, name, command string) koewire.ProjectProcess {
	t.Helper()
	d, err := h.s.Define(projA, Input{Name: name, Command: command})
	if err != nil {
		t.Fatal(err)
	}
	return d.Process
}

func (h *harness) start(t *testing.T, id string) koewire.ProjectProcess {
	t.Helper()
	p, already, err := h.s.Start(projA, id)
	if err != nil || already {
		t.Fatalf("start: %+v already=%v %v", p, already, err)
	}
	return p
}

func (h *harness) waitOutput(t *testing.T, id, want string) []string {
	t.Helper()
	var lines []string
	testutil.Eventually(t, "output "+want, testTimeout, func() bool {
		var err error
		lines, _, err = h.s.Output(projA, id, nil, 0)
		return err == nil && slices.Contains(lines, want)
	})
	return lines
}

// parent puts in dir a program that starts a child that sleeps 300 s,
// writes the child's pid to pidFile and waits as long: a process with a
// grandchild of the project's process. It returns the program's path.
func parent(t *testing.T, dir, pidFile string) string {
	t.Helper()
	child := fakecli.Write(t, filepath.Join(dir, "child"), fakecli.Spec{SleepMS: 300_000})
	return fakecli.Write(t, filepath.Join(dir, "parent"), fakecli.Spec{Spawn: []string{child}, ChildPid: pidFile, SleepMS: 300_000})
}

// The life of a process: define, start, output, a second start, stop. The
// process obeys SIGINT and says so: the stop ends it with Ctrl+C, never
// with the group's close, which would only come after testTimeout.
func TestProcessLifecycle(t *testing.T) {
	h := newHarness(t, func(d *Deps) { d.StopTimeout = testTimeout })
	// PowerShell's way to see Ctrl+C: the command stops and finally runs,
	// where the output stream is closed already: it writes to the console.
	d, err := h.s.Define(projA, Input{Name: "Web", Command: testshell.Line(
		"trap 'echo got-sigint; exit 130' INT; echo hola; sleep 60 & wait",
		"try { echo hola; sleep 60 } finally { [Console]::WriteLine('got-sigint') }")})
	if err != nil {
		t.Fatal(err)
	}
	p := d.Process
	if !d.Created || p.ID != strings.ToLower(p.ID) || !validID(p.ID) || p.State != koewire.ProjectProcessStateIdle || p.ProjectID != projA || p.PID != nil {
		t.Fatalf("defined %+v", d)
	}
	if ups := h.pub.upserts(p.ID); len(ups) != 1 || ups[0].Rev != p.Rev {
		t.Fatalf("upserts after define %+v", ups)
	}
	ev := h.pub.All()[0]
	if ev.Topic != session.ProjectTopic(projA) {
		t.Errorf("topic %+v", ev.Topic)
	}
	if list, _ := h.s.List(projA); len(list) != 1 || list[0].ID != p.ID || list[0].State != koewire.ProjectProcessStateIdle {
		t.Fatalf("list %+v", list)
	}

	run := h.start(t, p.ID)
	if run.State != koewire.ProjectProcessStateRunning || run.PID == nil || run.StartedAt == nil || run.Rev <= p.Rev ||
		run.WorkingDirectory == nil || *run.WorkingDirectory != filepath.Clean(h.root) {
		t.Fatalf("started %+v", run)
	}
	h.waitOutput(t, p.ID, "hola")

	again, already, err := h.s.Start(projA, p.ID)
	if err != nil || !already || again.PID == nil || *again.PID != *run.PID {
		t.Fatalf("second start %+v already=%v %v", again, already, err)
	}

	pid := int(*run.PID)
	stopped, err := h.s.Stop(projA, p.ID)
	if err != nil || stopped.State != koewire.ProjectProcessStateStopped || stopped.EndedAt == nil || stopped.PID != nil || stopped.ExitCode != nil {
		t.Fatalf("stop %+v %v", stopped, err)
	}
	if lines, _, err := h.s.Output(projA, p.ID, nil, 0); err != nil || !slices.ContainsFunc(lines, func(l string) bool { return strings.HasSuffix(l, "got-sigint") }) {
		t.Errorf("the stop did not end it with Ctrl+C: output %q, %v", lines, err)
	}
	procs.WaitExited(t, time.Second, pid)
	if states := statesOf(h.pub.upserts(p.ID)); !slices.Equal(states, []koewire.ProjectProcessState{"idle", "running", "stopping", "stopped"}) {
		t.Errorf("states published %v", states)
	}
	// Stopping it again does nothing.
	if again, err := h.s.Stop(projA, p.ID); err != nil || again.State != koewire.ProjectProcessStateStopped || again.Rev != stopped.Rev {
		t.Errorf("second stop %+v %v", again, err)
	}
}

func statesOf(ps []koewire.ProjectProcess) []koewire.ProjectProcessState {
	var out []koewire.ProjectProcessState
	var last int64
	for _, p := range ps {
		if p.Rev <= last {
			panic("revisions do not grow")
		}
		last = p.Rev
		out = append(out, p.State)
	}
	return out
}

// A process that ignores SIGINT still ends, closed by
// the host, within 12 s.
func TestStopIgnoringSIGINT(t *testing.T) {
	h := newHarness(t, func(d *Deps) { d.StopTimeout = 0 }) // the real 4 s
	p := h.define(t, "Terco", testshell.Line("trap '' INT; echo listo; sleep 60",
		"[Console]::TreatControlCAsInput = $true; echo listo; sleep 60"))
	run := h.start(t, p.ID)
	h.waitOutput(t, p.ID, "listo")
	began := time.Now()
	stopped, err := h.s.Stop(projA, p.ID)
	took := time.Since(began)
	if err != nil || stopped.State != koewire.ProjectProcessStateStopped {
		t.Fatalf("stop %+v %v", stopped, err)
	}
	if took < 3*time.Second || took > 12*time.Second {
		t.Errorf("stop took %v, want about 4 s and < 12 s", took)
	}
	procs.WaitExited(t, time.Second, int(*run.PID))
}

// Ending by itself with code 0 is exited, with code 3
// failed.
func TestExitCodes(t *testing.T) {
	h := newHarness(t, nil)
	ok := h.define(t, "Bien", testshell.Line("true", "exit 0"))
	bad := h.define(t, "Mal", "exit 3")
	h.start(t, ok.ID)
	h.start(t, bad.ID)
	if p := h.pub.waitState(t, ok.ID, koewire.ProjectProcessStateExited); p.ExitCode == nil || *p.ExitCode != 0 || p.EndedAt == nil {
		t.Errorf("exited %+v", p)
	}
	if p := h.pub.waitState(t, bad.ID, koewire.ProjectProcessStateFailed); p.ExitCode == nil || *p.ExitCode != 3 {
		t.Errorf("failed %+v", p)
	}
}

// A restart keeps the earlier output, after the
// localized separator in the screen and a blank line in the plain text.
func TestRestartKeepsOutputWithSeparator(t *testing.T) {
	h := newHarness(t, nil)
	p := h.define(t, "Web", "echo hola; sleep 60")
	first := h.start(t, p.ID)
	h.waitOutput(t, p.ID, "hola")
	second, err := h.s.Restart(projA, p.ID)
	if err != nil || second.State != koewire.ProjectProcessStateRunning || second.PID == nil || *second.PID == *first.PID {
		t.Fatalf("restart %+v %v", second, err)
	}
	procs.WaitExited(t, time.Second, int(*first.PID))
	testutil.Eventually(t, "the second hola", testTimeout, func() bool {
		lines, _, _ := h.s.Output(projA, p.ID, nil, 0)
		n := 0
		for _, l := range lines {
			if l == "hola" {
				n++
			}
		}
		return n == 2 && slices.Contains(lines, "")
	})
	tm := h.term(p.ID)
	dump := string(tm.Dump())
	if !strings.Contains(dump, "Restarted · ") || strings.Count(dump, "hola") != 2 {
		t.Errorf("the screen after a restart: %q", dump)
	}
	// Stopped and started again: one more separator.
	if _, err := h.s.Stop(projA, p.ID); err != nil {
		t.Fatal(err)
	}
	h.start(t, p.ID)
	testutil.Eventually(t, "the third run's output", testTimeout, func() bool {
		return strings.Count(string(h.term(p.ID).Dump()), "Restarted · ") == 2 && strings.Count(string(h.term(p.ID).Dump()), "hola") == 3
	})
}

// term is the last run's terminal of process id of projA.
func (h *harness) term(id string) termDumper {
	p := h.s.proc(projA, id)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term
}

type termDumper interface{ Dump() []byte }

// Two starts at once launch one process.
func TestConcurrentStartsLaunchOne(t *testing.T) {
	h := newHarness(t, nil)
	p := h.define(t, "Web", "sleep 60")
	var wg sync.WaitGroup
	pids := make([]int64, 8)
	var already int
	var mu sync.Mutex
	for i := range pids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pp, a, err := h.s.Start(projA, p.ID)
			if err != nil || pp.PID == nil {
				t.Errorf("start %+v %v", pp, err)
				return
			}
			mu.Lock()
			pids[i] = *pp.PID
			if a {
				already++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if already != len(pids)-1 || slices.Compact(slices.Clone(pids))[0] != pids[0] || len(slices.Compact(slices.Clone(pids))) != 1 {
		t.Errorf("pids %v, already running %d", pids, already)
	}
}

// Removing a running process stops it first.
func TestRemoveRunning(t *testing.T) {
	h := newHarness(t, nil)
	p := h.define(t, "Web", "sleep 60")
	run := h.start(t, p.ID)
	if err := h.s.Remove(projA, p.ID); err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, time.Second, int(*run.PID))
	evs := h.pub.All()
	last := evs[len(evs)-1]
	if r, ok := last.Frame.(*koewire.ProcessRemoved); !ok || r.ProcessID != p.ID || r.ProjectID != projA || last.Topic.ProjectID != projA {
		t.Fatalf("last event %+v", last)
	}
	if states := statesOf(h.pub.upserts(p.ID)); states[len(states)-1] != koewire.ProjectProcessStateStopped {
		t.Errorf("states before the removal %v", states)
	}
	if list, _ := h.s.List(projA); len(list) != 0 {
		t.Errorf("list after remove %+v", list)
	}
	if _, _, err := h.s.Start(projA, p.ID); rpcCode(err) != koewire.RPCErrorCodeNotFound {
		t.Errorf("start after remove: %v", err)
	}
}

// The process group is in the tracker with owner
// project/<id>, and OwnerOf a grandchild is that owner.
func TestOwnerOfGrandchild(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	h := newHarness(t, nil)
	// exit 0 after it: the shell does not exec the program, which stays
	// its child.
	p := h.define(t, "Nieto", testshell.Run(parent(t, dir, pidFile))+"; exit 0")
	run := h.start(t, p.ID)
	grandchild := testutil.ReadPid(t, pidFile, testTimeout)
	if info, err := platform.ProcessInfo(grandchild); err != nil || info.PPID == int(*run.PID) {
		t.Fatalf("pid %d is not a grandchild of %d (%+v, %v)", grandchild, *run.PID, info, err)
	}
	if o, ok := h.host.OwnerOf(grandchild); !ok || o != host.ProjectOwner(projA) {
		t.Errorf("OwnerOf(grandchild) = %v %v", o, ok)
	}
	data, err := os.ReadFile(filepath.Join(h.state, host.TrackerFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"project"`) || !strings.Contains(string(data), projA) || !strings.Contains(string(data), "proc:Nieto") {
		t.Errorf("tracker file %s", data)
	}
	if _, err := h.s.Stop(projA, p.ID); err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, testTimeout, int(*run.PID), grandchild)
}

// The environment and folder of a run.
func TestEnvironmentAndFolder(t *testing.T) {
	h := newHarness(t, nil)
	if err := os.Mkdir(filepath.Join(h.root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := h.s.Define(projA, Input{Name: "Env", Command: testshell.Line(`echo "$KOECODE_PROCESS|$KOECODE_PROJECT|$(pwd -P)"`,
		`echo "$env:KOECODE_PROCESS|$env:KOECODE_PROJECT|$((Get-Location).ProviderPath)"`), Folder: " web "})
	if err != nil || len(d.Warnings) != 0 {
		t.Fatalf("define %+v %v", d, err)
	}
	h.start(t, d.Process.ID)
	want, _ := filepath.EvalSymlinks(filepath.Join(h.root, "web"))
	h.waitOutput(t, d.Process.ID, "Env|Proyecto A|"+want)
}

// The errors and warnings of the edge cases; the ones a person reads
// carry their reason as RpcError.detail.
func TestErrorsAndWarnings(t *testing.T) {
	h := newHarness(t, nil)
	wantRPC := func(err error, code koewire.RPCErrorCode) {
		t.Helper()
		if got := rpcCode(err); got != code {
			t.Errorf("error %v: code %q, want %q", err, got, code)
		}
	}
	wantDetail := func(err error, want koewire.Text) {
		t.Helper()
		var re *rpc.Error
		if !errors.As(err, &re) || re.Detail == nil || !reflect.DeepEqual(*re.Detail, want) {
			t.Errorf("error %v: detail %#v, want %#v", err, re, want)
		}
	}
	other := "5e0b7a2c-1d3e-4f5a-8b6c-7d8e9f0a1b2c"
	_, err := h.s.Define(other, Input{Name: "x", Command: "y"})
	wantRPC(err, koewire.RPCErrorCodeNotFound)
	wantDetail(err, koewire.Text{Code: "project_not_found", Args: map[string]any{"project": other}, Text: "Project " + other + " does not exist"})
	_, err = h.s.List(other)
	wantRPC(err, koewire.RPCErrorCodeNotFound)
	_, _, err = h.s.Start(projA, other)
	wantRPC(err, koewire.RPCErrorCodeNotFound)
	_, err = h.s.Stop(other, other)
	wantRPC(err, koewire.RPCErrorCodeNotFound)
	_, _, err = h.s.Start(projA, other)
	wantDetail(err, koewire.Text{Code: "process_error_not_found", Text: "That process does not exist."})
	_, _, err = h.s.Output(projA, other, nil, 0)
	wantRPC(err, koewire.RPCErrorCodeNotFound)
	wantRPC(h.s.Remove(projA, other), koewire.RPCErrorCodeNotFound)
	_, err = h.s.Define(projA, Input{Name: "  ", Command: "y"})
	wantRPC(err, koewire.RPCErrorCodeInvalidParams)
	wantDetail(err, koewire.Text{Code: "process_error_name_required", Text: "Give the process a name."})
	h.define(t, "Web", "sleep 1")
	o := h.define(t, "Otro", "sleep 1")
	_, err = h.s.Define(projA, Input{ID: o.ID, Name: "web", Command: "y"})
	wantRPC(err, koewire.RPCErrorCodeConflict)
	wantDetail(err, koewire.Text{Code: "process_error_name_taken", Args: map[string]any{"name": "web"},
		Text: "There is already a process called “web” in this project."})
	if _, err := h.s.Define(projB, Input{Name: "web", Command: "y", Folder: "/"}); err != nil {
		t.Errorf("the same name in another project: %v", err)
	}

	// No root and a relative folder: saved with a warning, fails to start.
	d, err := h.s.Define(projB, Input{Name: "Rel", Command: "true", Folder: "sub"})
	if err != nil || len(d.Warnings) != 1 || d.Warnings[0].Code != koewire.ProcessWarningCodeFolderUnresolved || !strings.Contains(d.Warnings[0].Message, "root") {
		t.Fatalf("define without a root %+v %v", d, err)
	}
	_, _, err = h.s.Start(projB, d.Process.ID)
	wantRPC(err, koewire.RPCErrorCodeInvalidParams)
	wantDetail(err, koewire.Text{Code: "process_error_no_root", Text: "The project has no root folder: use an absolute folder."})
	// A folder that does not exist: the path in the message.
	d, err = h.s.Define(projA, Input{Name: "Missing", Command: "true", Folder: "no/such"})
	if err != nil || len(d.Warnings) != 1 || d.Warnings[0].Code != koewire.ProcessWarningCodeFolderUnresolved {
		t.Fatalf("define with a missing folder %+v %v", d, err)
	}
	_, _, err = h.s.Start(projA, d.Process.ID)
	wantRPC(err, koewire.RPCErrorCodeUnavailable)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(h.root, "no/such")) {
		t.Errorf("missing folder error %v", err)
	}
	if re := (*rpc.Error)(nil); !errors.As(err, &re) || re.Detail == nil || re.Detail.Code != "process_error_folder_missing" ||
		!strings.Contains(re.Detail.Text, filepath.FromSlash("no/such")) {
		t.Errorf("missing folder detail %#v", re)
	}
	if p, _ := h.s.current(h.s.proc(projA, d.Process.ID)); p.State != koewire.ProjectProcessStateIdle {
		t.Errorf("state after a folder error %+v", p)
	}

	// The shell cannot be launched: failed -1, unavailable.
	bad := newHarness(t, func(d *Deps) { d.Shell = "/nonexistent/shell" })
	p := bad.define(t, "Web", "true")
	got, _, err := bad.s.Start(projA, p.ID)
	wantRPC(err, koewire.RPCErrorCodeUnavailable)
	wantDetail(err, koewire.Text{Code: "process_error_launch", Args: map[string]any{"command": "true"}, Text: "Could not launch “true”."})
	if got.State != koewire.ProjectProcessStateFailed || got.ExitCode == nil || *got.ExitCode != -1 {
		t.Errorf("launch failure %+v", got)
	}
}

// Changing a running process: restart_required for its command or folder;
// a rename keeps its run and output.
func TestRedefineRunning(t *testing.T) {
	h := newHarness(t, nil)
	p := h.define(t, "Web", "echo hola; sleep 60")
	run := h.start(t, p.ID)
	h.waitOutput(t, p.ID, "hola")
	d, err := h.s.Define(projA, Input{ID: p.ID, Name: "Web2", Command: "echo hola; sleep 60"})
	if err != nil || d.Created || len(d.Warnings) != 0 || d.Process.State != koewire.ProjectProcessStateRunning || *d.Process.PID != *run.PID {
		t.Fatalf("rename %+v %v", d, err)
	}
	h.waitOutput(t, p.ID, "hola")
	d, err = h.s.Define(projA, Input{ID: p.ID, Name: "Web2", Command: "echo adios; sleep 60"})
	if err != nil || len(d.Warnings) != 1 || d.Warnings[0].Code != koewire.ProcessWarningCodeRestartRequired {
		t.Fatalf("new command %+v %v", d, err)
	}
	// The renamed process stops from its old slot and starts in its new one.
	if _, err := h.s.Restart(projA, p.ID); err != nil {
		t.Fatal(err)
	}
	h.waitOutput(t, p.ID, "adios")
	if slots := h.host.Slots(host.ProjectOwner(projA)); !slices.Equal(slots, []string{"proc:Web2"}) {
		t.Errorf("live slots %v", slots)
	}
}

func TestOutputLines(t *testing.T) {
	h := newHarness(t, nil)
	p := h.define(t, "Seq", testshell.Line("i=1; while [ $i -le 1500 ]; do echo $i; i=$((i+1)); done", "1..1500 | ForEach-Object { $_ }"))
	h.start(t, p.ID)
	h.pub.waitState(t, p.ID, koewire.ProjectProcessStateExited)
	for _, c := range []struct {
		ask  *int64
		n    int
		last string
	}{{nil, 100, "1500"}, {ptr(int64(0)), 1, "1500"}, {ptr(int64(5000)), 1000, "1500"}, {ptr(int64(3)), 3, "1500"}} {
		lines, _, err := h.s.Output(projA, p.ID, c.ask, 0)
		if err != nil || len(lines) != c.n || lines[len(lines)-1] != c.last {
			t.Errorf("Output(%v): %d lines, last %q, %v", c.ask, len(lines), lines[len(lines)-1], err)
		}
	}
}

// process.output keeps to its result budget: 1000 lines of 400 bytes
// that JSON escapes six times over do not fit in a KoeWire frame, so the
// newest that fit are given.
func TestOutputFitsTheBudget(t *testing.T) {
	// The terminal as wide as it gets, wider than the lines: ConPTY
	// renders the output at the terminal's width, and a line wider than it
	// comes as several.
	h := newHarness(t, func(d *Deps) { d.Cols, d.Rows = term.MaxCols, DefaultRows })
	p := h.define(t, "Wide", testshell.Line(`s=$(printf '%0400d' 0 | tr 0 '<'); i=1; while [ $i -le 1000 ]; do echo "$i $s"; i=$((i+1)); done`,
		`$s = '<' * 400; 1..1000 | ForEach-Object { "$_ $s" }`))
	h.start(t, p.ID)
	h.pub.waitState(t, p.ID, koewire.ProjectProcessStateExited)
	const budget = 1<<20 - 4<<10
	lines, pp, err := h.s.Output(projA, p.ID, ptr(int64(1000)), budget)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := json.Marshal(koewire.ProcessOutputResult{Lines: lines, Process: pp})
	if err != nil {
		t.Fatal(err)
	}
	if len(enc) > budget || len(enc) < budget*3/4 {
		t.Errorf("a result of %d bytes in JSON for a budget of %d", len(enc), budget)
	}
	if len(lines) == 0 || len(lines) >= 1000 || !strings.HasPrefix(lines[len(lines)-1], "1000 ") {
		t.Errorf("%d lines, the last %.10q: want the newest that fit", len(lines), lines[len(lines)-1])
	}
	if all, _, _ := h.s.Output(projA, p.ID, ptr(int64(1000)), 0); len(all) != 1000 {
		t.Errorf("without a budget: %d lines", len(all))
	}
}

func ptr[T any](v T) *T { return &v }

func TestResolveFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	for _, c := range []struct {
		folder, root, want string
		code               koewire.RPCErrorCode
	}{
		{"", root, root, ""},
		{"a/b", root, filepath.Join(root, "a", "b"), ""},
		{" a/../a ", root, filepath.Join(root, "a"), ""},
		{root + "/a", "", filepath.Join(root, "a"), ""},
		{"~", "", home, ""},
		{"", "", "", koewire.RPCErrorCodeInvalidParams},
		{"a", "", "", koewire.RPCErrorCodeInvalidParams},
		{"nope", root, "", koewire.RPCErrorCodeUnavailable},
	} {
		got, err := resolveFolder(c.folder, c.root)
		var code koewire.RPCErrorCode
		if err != nil {
			code = err.Code
		}
		if got != c.want || code != c.code {
			t.Errorf("resolveFolder(%q, %q) = %q %v, want %q %q", c.folder, c.root, got, err, c.want, c.code)
		}
	}
}

// The engine's orderly stop ends every process group
// with SIGHUP and SIGTERM (before the grace runs out), its grandchildren
// too; the processes end as stopped and nothing launches afterwards. On
// Windows, which has no such signals, the job ends the whole tree.
func TestShutdownEndsProcesses(t *testing.T) {
	dir := t.TempDir()
	pidFile, mark := filepath.Join(dir, "pid"), filepath.Join(dir, "mark")
	h := newHarness(t, func(d *Deps) { d.Env = append(d.Env, "MARK="+mark) })
	web := h.define(t, "Web", testshell.Line(
		`trap 'echo hup >> "$MARK"' HUP; trap 'echo term >> "$MARK"; exit 0' TERM; `+testshell.Run(parent(t, dir, pidFile))+` & while :; do sleep 0.1; done`,
		testshell.Run(parent(t, dir, pidFile))))
	idle := h.define(t, "Quieto", "sleep 60")
	run := h.start(t, web.ID)
	grandchild := testutil.ReadPid(t, pidFile, testTimeout)

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	if err := h.s.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, time.Second, int(*run.PID), grandchild)
	if took := time.Since(start); took >= 2*time.Second {
		t.Errorf("shutdown took %v, the grace is 2s: the group needed SIGKILL", took)
	}
	if data, err := os.ReadFile(mark); runtime.GOOS != "windows" && (err != nil || !strings.Contains(string(data), "hup") || !strings.Contains(string(data), "term")) {
		t.Errorf("the process did not get SIGHUP and SIGTERM: %q %v", data, err)
	}
	h.pub.waitState(t, web.ID, koewire.ProjectProcessStateStopped)
	if _, _, err := h.s.Start(projA, idle.ID); rpcCode(err) != koewire.RPCErrorCodeUnavailable {
		t.Errorf("start after shutdown: %v", err)
	}
	if list, _ := h.s.List(projA); len(list) != 2 || list[1].State != koewire.ProjectProcessStateIdle {
		t.Errorf("list after shutdown %+v", list)
	}
}

// After an engine that died, the next start's
// cleanup (host.OpenDir on the same state) ends the process groups it left,
// and the processes are listed idle with their definitions.
func TestEngineDeathCleanup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	var deps Deps
	h := newHarness(t, func(d *Deps) { deps = *d })
	d, err := h.s.Define(projA, Input{Name: "Web", Command: testshell.Run(parent(t, dir, pidFile)), Folder: ".", URL: "http://localhost:3000"})
	if err != nil {
		t.Fatal(err)
	}
	run := h.start(t, d.Process.ID)
	grandchild := testutil.ReadPid(t, pidFile, testTimeout)

	// The engine "dies": its host is left as it is, and a new one opens
	// the same state.
	h2, err := host.OpenDir(h.state, host.Config{Grace: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, testTimeout, int(*run.PID), grandchild)
	deps.Host, deps.Publisher = h2, &recorder{}
	s2, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s2.List(projA)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v %v", list, err)
	}
	p := list[0]
	if p.State != koewire.ProjectProcessStateIdle || p.PID != nil || p.ID != d.Process.ID || p.Name != "Web" ||
		p.Command != d.Process.Command || p.Folder == nil || *p.Folder != "." || p.URL == nil || *p.URL != "http://localhost:3000" ||
		p.CreatedAt != d.Process.CreatedAt {
		t.Errorf("after the restart %+v, defined %+v", p, d.Process)
	}
	if _, err := s2.Terminal(p.ID); rpcCode(err) != koewire.RPCErrorCodeNotFound {
		t.Errorf("terminal of a process that has not run: %v", err)
	}
}

// Two projects that share a process id from before ids were unique: the
// terminal of the id is the one of the process that started last, whatever
// the map's order.
func TestTerminalOfASharedIDIsTheLastStarted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), DirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	for _, proj := range []string{projA, projB} {
		quoted, _ := json.Marshal(folder)
		data := `{"version":1,"processes":[{"id":"` + procX + `","name":"Shared","command":"echo from-` + proj[:4] +
			`; sleep 30","folder":` + string(quoted) + `,"created_at":"2026-01-01T00:00:00Z"}]}`
		if err := os.WriteFile(filepath.Join(dir, proj+".json"), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, func(d *Deps) { d.Dir = dir })
	for _, proj := range []string{projA, projB, projA} {
		if _, err := h.s.Stop(proj, procX); err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.s.Start(proj, procX); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond) // a later started_at
		for range 20 {
			tm, err := h.s.Terminal(procX)
			if err != nil {
				t.Fatal(err)
			}
			p := h.s.proc(proj, procX)
			p.mu.Lock()
			want := p.term
			p.mu.Unlock()
			if tm != want {
				t.Fatalf("after starting it in %s, Terminal gave another project's", proj)
			}
		}
	}
}

// An edit while the process starts: the start goes on with the command it
// read, the edit says it needs a restart, and the process published last is
// the edited one.
func TestRedefineStarting(t *testing.T) {
	h := newHarness(t, nil)
	p := h.define(t, "Web", "echo hola; sleep 60")
	h.s.launchMu.Lock()
	started := make(chan error, 1)
	go func() {
		_, _, err := h.s.Start(projA, p.ID)
		started <- err
	}()
	testutil.Eventually(t, "the start in progress", 5*time.Second, func() bool {
		h.s.mu.Lock()
		defer h.s.mu.Unlock()
		return h.s.starting[projA] == 1
	})
	d, err := h.s.Define(projA, Input{ID: p.ID, Name: "Web", Command: "echo adios; sleep 60"})
	h.s.launchMu.Unlock()
	if err != nil || len(d.Warnings) != 1 || d.Warnings[0].Code != koewire.ProcessWarningCodeRestartRequired {
		t.Errorf("edit during the start %+v %v", d, err)
	}
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	h.waitOutput(t, p.ID, "hola")
	if last := h.pub.waitState(t, p.ID, koewire.ProjectProcessStateRunning); last.Command != "echo adios; sleep 60" {
		t.Errorf("published last with the command %q", last.Command)
	}
	// Back to the command that runs: nothing to restart for.
	if d, err := h.s.Define(projA, Input{ID: p.ID, Name: "Web", Command: "echo hola; sleep 60"}); err != nil || len(d.Warnings) != 0 {
		t.Errorf("edit back %+v %v", d, err)
	}
}
