// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// The end-to-end tests of the rollback: the test plays the service manager
// (systemd's Restart=always, launchd's KeepAlive), starting `koecode serve`
// again two seconds after it ends, as the units of `koecode service install`
// do (RestartSec=2, ThrottleInterval 2). Version A, under it, installs B: a
// good B starts, listens, recovers the sessions and confirms; a B that fails
// at every start gives A back within 4 starts; a B that never listens gives
// A back, listening, within 90 s of its start. Binaries are real, built with
// the test key (update_test.go); the bad B is stamped with a fault
// (updater.TestFault), so it says its version right and passes every check
// before it fails.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/enginetest"
)

// supRestartDelay is how long the test's service manager waits before it
// starts the engine again (RestartSec=2 of the systemd unit).
const supRestartDelay = 2 * time.Second

// supStart is one start of the engine by the service manager.
type supStart struct {
	at      time.Time
	version string // `koecode version` of the installed binary at the start
	ended   time.Time
	code    int
	out     *buffer
}

// supervisor is the test's service manager: it runs the installed binary's
// `koecode serve` and starts it again whenever it ends.
type supervisor struct {
	t    *testing.T
	exe  string
	args []string
	env  []string

	mu       sync.Mutex
	starts   []*supStart
	cur      *exec.Cmd
	stopping bool
	stopc    chan struct{}
	done     chan struct{}
}

// exitRestart is the code koecode serve exits with after an update or a
// restart when idle, for the service manager to start it again (EX_TEMPFAIL,
// cmd/koecode/serve_shutdown.go).
const exitRestart = 75

// supervise starts serving e's data with exe under the test's service
// manager; it stops at the end of the test. The engine sees
// KOECODE_SUPERVISED, as the unit of `koecode service install` sets it, so
// it takes itself as supervised.
func supervise(t *testing.T, e *engine, exe string) *supervisor {
	t.Helper()
	s := &supervisor{
		t:     t,
		exe:   exe,
		args:  append([]string{"serve", "--data-dir", e.data, "--socket", e.sock, "--listen", "none", "--name", e.name, "--debug"}, noDefaultRelay...),
		env:   append(e.env(), "KOECODE_SUPERVISED=ai.koecode.standalone"),
		stopc: make(chan struct{}),
		done:  make(chan struct{}),
	}
	go s.loop()
	t.Cleanup(s.stop)
	return s
}

func (s *supervisor) loop() {
	defer close(s.done)
	for {
		ver := "?"
		if out, err := exec.Command(s.exe, "version").Output(); err == nil {
			if f := strings.Fields(string(out)); len(f) >= 2 {
				ver = f[1]
			}
		}
		st := &supStart{version: ver, out: &buffer{}}
		cmd := exec.Command(s.exe, s.args...)
		cmd.Env = s.env
		cmd.Stdout, cmd.Stderr = st.out, st.out
		s.mu.Lock()
		if s.stopping {
			s.mu.Unlock()
			return
		}
		st.at = time.Now()
		if err := cmd.Start(); err != nil {
			s.mu.Unlock()
			s.t.Errorf("supervisor: starting %s: %v", s.exe, err)
			return
		}
		s.starts = append(s.starts, st)
		s.cur = cmd
		s.mu.Unlock()

		err := cmd.Wait()
		s.mu.Lock()
		st.ended, st.code = time.Now(), exitCode(err)
		s.cur = nil
		s.mu.Unlock()
		select {
		case <-time.After(supRestartDelay):
		case <-s.stopc:
			return
		}
	}
}

// stop ends the loop and the engine running (enginetest.Terminate, then
// a kill).
func (s *supervisor) stop() {
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		<-s.done
		return
	}
	s.stopping = true
	close(s.stopc)
	cur := s.cur
	s.mu.Unlock()
	if cur != nil {
		enginetest.Terminate(cur.Process)
	}
	select {
	case <-s.done:
	case <-time.After(stopTimeout):
		s.mu.Lock()
		if s.cur != nil {
			_ = s.cur.Process.Kill()
		}
		s.mu.Unlock()
		<-s.done
	}
}

// history is a copy of the starts so far.
func (s *supervisor) history() []supStart {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]supStart, len(s.starts))
	for i, st := range s.starts {
		out[i] = *st
	}
	return out
}

// report is every start with its output, for a failure's message.
func (s *supervisor) report() string {
	var b strings.Builder
	for i, st := range s.history() {
		end := "running"
		if !st.ended.IsZero() {
			end = fmt.Sprintf("exit %d after %s", st.code, st.ended.Sub(st.at).Round(10*time.Millisecond))
		}
		fmt.Fprintf(&b, "--- start %d: version %s, %s ---\n%s", i+1, st.version, end, st.out.String())
	}
	return b.String()
}

// updateStatus asks the engine listening on e's socket for
// engine.update_status; nil while no engine answers.
func updateStatus(e *engine) *koewire.EngineUpdateStatusResult {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := client.Dial(ctx, client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		return nil
	}
	defer c.Close()
	st, err := client.Call(ctx, c, koewire.RPCEngineUpdateStatus, &koewire.EngineUpdateStatusParams{})
	if err != nil {
		return nil
	}
	return st
}

// waitListening waits until the engine on e's socket is version and
// returns its status and when it first answered.
func waitListening(t *testing.T, e *engine, s *supervisor, version string, timeout time.Duration) (*koewire.EngineUpdateStatusResult, time.Time) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if st := updateStatus(e); st != nil && st.Installed == version {
			return st, time.Now()
		}
		if time.Now().After(deadline) {
			t.Fatalf("no engine %s listening after %s:\n%s\n--- engine.log ---\n%s", version, timeout, s.report(), engineLog(e))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func engineLog(e *engine) string {
	b, _ := os.ReadFile(filepath.Join(e.data, "logs", "engine.log"))
	return string(b)
}

// rollbackSetup is A installed, serving e's data under the test's service
// manager, with site publishing binB as B.
type rollbackSetup struct {
	e    *engine
	in   *updInstall
	site *updSite
	sup  *supervisor
}

// newRollbackSetup installs binA (with the extra ldflags of A) next to an
// engine's data, publishes binB as B and starts A under the service
// manager; it returns once A listens.
func newRollbackSetup(t *testing.T, binA, binB string) *rollbackSetup {
	t.Helper()
	bytesB, err := os.ReadFile(binB)
	if err != nil {
		t.Fatal(err)
	}
	site := newUpdSite(t)
	site.publish("stable", updVersionB, bytesB, updPublish{})
	e := newEngine(t, script.Script{Turns: [][]script.Step{{script.Say("Respuesta: {{prompt}}"), script.Stop()}}})
	e.name = "motor-update-e2e"
	e.extraEnv = append(e.extraEnv, updater.BaseEnv+"="+site.srv.URL)
	in := installUpdateBinary(t, site, binA)
	in.data, in.home = e.data, e.home
	sup := supervise(t, e, in.exe)
	st, _ := waitListening(t, e, sup, updVersionA, waitTimeout)
	if st.Supervised == nil || !*st.Supervised {
		t.Fatalf("A does not see its service manager: %+v", st)
	}
	return &rollbackSetup{e: e, in: in, site: site, sup: sup}
}

// startsOf is the starts of version since the index from.
func startsOf(h []supStart, version string, from int) []supStart {
	var out []supStart
	for _, st := range h[from:] {
		if st.version == version {
			out = append(out, st)
		}
	}
	return out
}

// TestUpdateRollbackGood: A under a service manager installs a good B when
// asked; B starts, listens, recovers the open sessions and confirms, in
// under 15 s from the request.
func TestUpdateRollbackGood(t *testing.T) {
	t.Parallel()
	rs := newRollbackSetup(t, buildUpdateBinary(t, updVersionA), buildUpdateBinary(t, updVersionB))
	e := rs.e
	sess := e.newSession(t, "antes de actualizar")
	starts := e.fakeStarts()
	if len(starts) != 1 || starts[0][0] != "--session-id" {
		t.Fatalf("fakeclaude starts %v", starts)
	}
	agentID := starts[0][1]
	turn := clientJSON[client.Turn](t, e, "send", sess.ID, "primero", "--wait")
	if turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}

	asked := time.Now()
	code, out, errOut := rs.in.run(t, "update", "--socket", e.sock)
	if code != 0 {
		t.Fatalf("koecode update: code %d\n%s%s", code, out, errOut)
	}
	t.Logf("koecode update with A running:\n%s", out)

	st, at := waitListening(t, e, rs.sup, updVersionB, 30*time.Second)
	// B confirms by removing the marker and then writing the confirmation
	// line (confirmUpdate): the line is the last step, so it is what the
	// test waits for. The marker alone can be gone before the line is out.
	confirmation := "Update to version " + updVersionB + " confirmed"
	testutil.Eventually(t, "B confirms", 15*time.Second, func() bool {
		h := rs.sup.history()
		last := h[len(h)-1]
		return last.version == updVersionB && strings.Contains(last.out.String(), confirmation)
	})
	confirmed := time.Since(asked)
	if m := rs.in.marker(t); m != nil {
		t.Errorf("B confirmed, but the marker is still there: %+v", m)
	}
	t.Logf("from koecode update to B listening %s, to B confirmed %s (want under 15 s)", at.Sub(asked).Round(10*time.Millisecond), confirmed.Round(10*time.Millisecond))
	if confirmed > 15*time.Second {
		t.Errorf("B confirmed %s after the request, want under 15 s", confirmed)
	}
	if st.LastRollback != nil {
		t.Errorf("status after a good update has a rollback: %+v", st.LastRollback)
	}
	if v := rs.in.version(t); v != updVersionB {
		t.Errorf("koecode version says %s", v)
	}
	want := []string{exeName}
	if runtime.GOOS == "windows" {
		// With the ConPTY directory beside the binary, selfcmd gives
		// the agent a separate PATH directory containing only the CLI.
		want = []string{"agent-path", "agent-path.lock", exeName}
		entries, err := os.ReadDir(filepath.Join(filepath.Dir(rs.in.exe), "agent-path"))
		if err != nil || len(entries) != 1 || entries[0].Name() != exeName {
			t.Fatalf("agent PATH after update: %v (%v)", entries, err)
		}
	}
	if names := rs.in.binDir(t); !slices.Equal(names, want) {
		t.Errorf("after confirming, the bin folder holds %v", names)
	}
	h := rs.sup.history()
	// A exits 75 (EX_TEMPFAIL) once B is installed, so the service
	// manager starts it again.
	if len(h) != 2 || h[0].version != updVersionA || h[0].code != exitRestart || h[1].version != updVersionB {
		t.Errorf("starts: want A (exit %d) then B:\n%s", exitRestart, rs.sup.report())
	}

	// B recovered the session open in A: it is there, and resumes the same
	// agent session.
	list := clientJSON[[]koewire.Session](t, e, "sessions")
	if !slices.ContainsFunc(list, func(s koewire.Session) bool { return strings.EqualFold(s.ID, sess.ID) && s.Name == sess.Name }) {
		t.Fatalf("session %s gone after the update: %+v", sess.ID, list)
	}
	code, out, errOut = e.client(t, "restart", sess.ID)
	if code != 0 || !strings.Contains(out, "restarted (ready)") {
		t.Fatalf("restart in B: %d\n%s%s", code, out, errOut)
	}
	starts = e.fakeStarts()
	if last := starts[len(starts)-1]; last != [2]string{"--resume", agentID} {
		t.Errorf("the session in B started with %v, want --resume %s", last, agentID)
	}
}

// TestUpdateRollbackCrashLoop: a B that fails at every start before it
// confirms gives A back within 4 starts, with no one stepping in; the status
// says B was rolled back and why, and A's periodic checks do not apply B
// again. A checks every second (a test build's interval) and, under its
// service manager and idle, applies B by itself.
func TestUpdateRollbackCrashLoop(t *testing.T) {
	t.Parallel()
	binA := buildUpdateBinary(t, updVersionA, "-X koecode.ai/engine/internal/updater.testCheck=1s")
	binB := buildUpdateBinary(t, updVersionB, "-X koecode.ai/engine/internal/updater.testFault="+updater.FaultExit)
	rs := newRollbackSetup(t, binA, binB)
	e := rs.e

	// A applies B on its own; B fails at every start, and A is back.
	h, st, back := waitRolledBack(t, rs, 90*time.Second)
	bStarts := startsOf(h, updVersionB, 0)
	t.Logf("starts of B before A was back: %d; A listening %s after B's first start (want at most 4 starts)", len(bStarts), back.Sub(bStarts[0].at).Round(10*time.Millisecond))
	if len(bStarts) > updater.MaxAttempts+1 {
		t.Errorf("B started %d times, want at most %d:\n%s", len(bStarts), updater.MaxAttempts+1, rs.sup.report())
	}
	for i, b := range bStarts {
		if b.code == 0 {
			t.Errorf("start %d of B ended with 0", i+1)
		}
	}
	if out := bStarts[len(bStarts)-1].out.String(); !strings.Contains(out, "Version "+updVersionB+" failed to start several times in a row: back to "+updVersionA) {
		t.Errorf("the last start of B does not say it rolled back:\n%s", out)
	}
	checkRollback(t, rs, st, koewire.EngineUpdateRollbackReasonCrashLoop, "failed to start several times in a row")

	// A's next checks still see B, held, and do not apply it again.
	time.Sleep(4 * time.Second)
	st = updateStatus(e)
	if st == nil || st.Installed != updVersionA || st.Available == nil || *st.Available != updVersionB || st.Held == nil || !*st.Held {
		t.Errorf("status after A's later checks: %+v, want B available and held", st)
	}
	if later := rs.sup.history(); len(later) != len(h) {
		t.Errorf("A applied B again on its own:\n%s", rs.sup.report())
	}
}

// TestUpdateRollbackBadFlags: a B that refuses the flags the service
// passes it fails before it makes a folder or opens its log, and still
// counts its starts: A is back within 4 starts.
func TestUpdateRollbackBadFlags(t *testing.T) {
	t.Parallel()
	binA := buildUpdateBinary(t, updVersionA, "-X koecode.ai/engine/internal/updater.testCheck=1s")
	binB := buildUpdateBinary(t, updVersionB, "-X koecode.ai/engine/internal/updater.testFault="+updater.FaultFlags)
	rs := newRollbackSetup(t, binA, binB)

	h, st, _ := waitRolledBack(t, rs, 90*time.Second)
	bStarts := startsOf(h, updVersionB, 0)
	if len(bStarts) > updater.MaxAttempts+1 {
		t.Errorf("B started %d times, want at most %d:\n%s", len(bStarts), updater.MaxAttempts+1, rs.sup.report())
	}
	for i, b := range bStarts[:len(bStarts)-1] {
		if b.code != 2 {
			t.Errorf("start %d of B ended with %d, want 2 (its flags refused)", i+1, b.code)
		}
	}
	if out := bStarts[len(bStarts)-1].out.String(); !strings.Contains(out, "Version "+updVersionB+" failed to start several times in a row: back to "+updVersionA) {
		t.Errorf("the last start of B does not say it rolled back:\n%s", out)
	}
	checkRollback(t, rs, st, koewire.EngineUpdateRollbackReasonCrashLoop, "failed to start several times in a row")
}

// TestUpdateRollbackDeadline: a B that starts but never listens, so never
// confirms, gives A back when its 60 s are up; A listens again within 90 s
// of B's start. The deadline is the real one.
func TestUpdateRollbackDeadline(t *testing.T) {
	t.Parallel()
	binB := buildUpdateBinary(t, updVersionB, "-X koecode.ai/engine/internal/updater.testFault="+updater.FaultHang)
	rs := newRollbackSetup(t, buildUpdateBinary(t, updVersionA), binB)

	code, out, errOut := rs.in.run(t, "update", "--socket", rs.e.sock)
	if code != 0 {
		t.Fatalf("koecode update: code %d\n%s%s", code, out, errOut)
	}
	h, st, back := waitRolledBack(t, rs, 2*time.Minute)
	bStarts := startsOf(h, updVersionB, 0)
	if len(bStarts) != 1 {
		t.Fatalf("B started %d times, want once:\n%s", len(bStarts), rs.sup.report())
	}
	b := bStarts[0]
	took := back.Sub(b.at)
	t.Logf("B started, never listened, exited %d after %s; A listening %s after B's start (want under 90 s)",
		b.code, b.ended.Sub(b.at).Round(10*time.Millisecond), took.Round(10*time.Millisecond))
	if took >= 90*time.Second {
		t.Errorf("A listened %s after B's start, want under 90 s", took)
	}
	if lived := b.ended.Sub(b.at); lived < updater.DefaultDeadline-time.Second {
		t.Errorf("B ended after %s, before its %s deadline", lived, updater.DefaultDeadline)
	}
	if b.code == 0 {
		t.Error("B ended with 0")
	}
	if out := b.out.String(); !strings.Contains(out, "Version "+updVersionB+" was not running in time: back to "+updVersionA) {
		t.Errorf("B does not say it rolled back:\n%s", out)
	}
	checkRollback(t, rs, st, koewire.EngineUpdateRollbackReasonDeadline, "was not running in time")
}

// waitRolledBack waits until A, started again after B, listens and reports
// a rollback; it returns the starts, A's status and when A answered.
func waitRolledBack(t *testing.T, rs *rollbackSetup, timeout time.Duration) ([]supStart, *koewire.EngineUpdateStatusResult, time.Time) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		h := rs.sup.history()
		firstB := slices.IndexFunc(h, func(st supStart) bool { return st.version == updVersionB })
		if firstB >= 0 && len(startsOf(h, updVersionA, firstB)) > 0 {
			if st := updateStatus(rs.e); st != nil && st.Installed == updVersionA && st.LastRollback != nil {
				return rs.sup.history(), st, time.Now()
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("A not back after %s:\n%s\n--- engine.log ---\n%s", timeout, rs.sup.report(), engineLog(rs.e))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// checkRollback checks what is left after B was rolled back: A installed and
// alone in its folder, no marker, and the rollback in the status and in
// `koecode update --check`.
func checkRollback(t *testing.T, rs *rollbackSetup, st *koewire.EngineUpdateStatusResult, reason koewire.EngineUpdateRollbackReason, reasonText string) {
	t.Helper()
	r := st.LastRollback
	if r.Version != updVersionB || r.RestoredTo != updVersionA || r.Reason != reason || r.Attempts < 1 {
		t.Errorf("status's last rollback %+v, want %s back to %s (%s)", r, updVersionB, updVersionA, reason)
	}
	if v := rs.in.version(t); v != updVersionA {
		t.Errorf("koecode version says %s, want %s", v, updVersionA)
	}
	if names := rs.in.binDir(t); !slices.Equal(names, []string{exeName}) {
		t.Errorf("after the rollback the bin folder holds %v", names)
	}
	if m := rs.in.marker(t); m != nil {
		t.Errorf("marker left: %+v", m)
	}
	code, out, errOut := rs.in.run(t, "update", "--check", "--socket", rs.e.sock)
	if want := "Last rollback: version " + updVersionB + " " + reasonText + "; back to " + updVersionA; code != 0 || !strings.Contains(out, want) {
		t.Errorf("koecode update --check: code %d, lacks %q:\n%s%s", code, want, out, errOut)
	}
	t.Logf("koecode update --check after the rollback:\n%s", out)
}
