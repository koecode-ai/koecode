// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/testutil/procs"
)

func readTracker(t *testing.T, dir string) trackerFile {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, TrackerFile))
	if err != nil {
		t.Fatal(err)
	}
	var f trackerFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTrackerRecordsOwnerAndForgets(t *testing.T) {
	needsSh(t)
	dir := t.TempDir()
	tr, err := OpenTracker(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := New(Config{Tracker: tr})
	owner := SessionOwner("s1")
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	tm, err := h.Start(owner, "agent", term.Spec{Path: "/bin/sleep", Args: []string{"300"}})
	if err != nil {
		t.Fatal(err)
	}
	pid := tm.Process().Pid()
	f := readTracker(t, dir)
	if len(f.Groups) != 1 {
		t.Fatalf("tracker file %+v", f)
	}
	g := f.Groups[0]
	if g.PGID != pid || g.Start == 0 || g.Label != "session/s1/agent" || g.Owner == nil || *g.Owner != owner || g.Slot != "agent" {
		t.Fatalf("tracked group %+v", g)
	}
	private.Check(t, filepath.Join(dir, TrackerFile))
	if live := tr.Live(); len(live) != 1 || live[0].PGID != pid || live[0].Start != g.Start {
		t.Fatalf("Live() = %+v", live)
	}
	if p := h.Processes(); len(p) != 1 || p[0].PGID != pid || *p[0].Owner != owner {
		t.Fatalf("Processes() = %+v", p)
	}
	if err := h.CloseOwner(testutil.Context(t, 10*time.Second), owner); err != nil {
		t.Fatal(err)
	}
	if f := readTracker(t, dir); len(f.Groups) != 0 {
		t.Fatalf("closed group still tracked: %+v", f)
	}
	if live := tr.Live(); len(live) != 0 {
		t.Fatalf("Live() after close = %+v", live)
	}
	if p := h.Processes(); len(p) != 0 {
		t.Fatalf("Processes() after close = %+v", p)
	}
}

// treeScript starts a shell with children and grandchildren in the
// background, writes every pid to $PIDS and waits.
const treeScript = `
echo $$ >> "$PIDS"
sleep 300 &
echo $! >> "$PIDS"
sh -c 'sleep 300 & echo $! >> "$PIDS"; sh -c "sleep 300" & echo $! >> "$PIDS"; wait' &
echo $! >> "$PIDS"
wait
`

// An engine run that dies leaves its groups in the tracker file, with or
// without an owner; the next run's CleanupStale ends them, with their
// descendants.
func TestCleanupStaleEndsGroupsOfADeadRun(t *testing.T) {
	needsSh(t)
	dir := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "pids")
	p, err := term.Start(term.Spec{
		Path:  "/bin/sh",
		Args:  []string{"-c", treeScript},
		Env:   append(os.Environ(), "PIDS="+pidFile),
		Grace: 500 * time.Millisecond,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := p.Read(buf); err != nil {
				return
			}
		}
	}()
	pids := testutil.ReadPids(t, pidFile, 5, 10*time.Second)
	info, err := platform.ProcessInfo(p.Pid())
	if err != nil {
		t.Fatal(err)
	}

	// A stranger that reuses a recorded pid must survive: it is recorded
	// with a wrong start time.
	stranger := exec.Command("/bin/sleep", "300")
	if _, err := platform.StartTree(stranger, platform.TreeSpec{}, nil); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stranger.Process.Kill(); _ = stranger.Wait() }()

	// What the dead run left: the tree without an owner, the stranger with
	// one.
	file := `{"groups":[` +
		`{"pgid":` + strconv.Itoa(p.Pid()) + `,"start":` + strconv.FormatUint(info.Start, 10) + `,"label":"S/agent"},` +
		`{"pgid":` + strconv.Itoa(stranger.Process.Pid) + `,"start":1,"owner":{"kind":"session","id":"s"},"slot":"shell"}]}`
	if err := os.WriteFile(filepath.Join(dir, TrackerFile), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}

	next, err := OpenTracker(dir)
	if err != nil {
		t.Fatal(err)
	}
	ended, err := next.CleanupStale(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(ended) != 1 || ended[0] != p.Pid() {
		t.Fatalf("CleanupStale ended %v, want [%d]", ended, p.Pid())
	}
	procs.WaitExited(t, 5*time.Second, pids...)
	if !procs.Running(stranger.Process.Pid) {
		t.Fatal("a process that reused a recorded pid was killed")
	}
	if f := readTracker(t, dir); len(f.Groups) != 0 {
		t.Fatalf("stale groups still listed: %+v", f)
	}
}

func TestNilTrackerIsInert(t *testing.T) {
	var tr *Tracker
	if g := tr.Add(Group{PGID: os.Getpid()}); g.Start == 0 {
		t.Fatal("Add on a nil tracker did not read the start time")
	}
	tr.Remove(1)
	tr.OnError(nil)
	if tr.Live() != nil {
		t.Fatal("nil tracker has live groups")
	}
	if ended, err := tr.CleanupStale(time.Second); ended != nil || err != nil {
		t.Fatal("nil tracker cleaned something")
	}
}

func TestOpenTrackerToleratesDamagedFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, TrackerFile), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := OpenTracker(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tr.CleanupStale(time.Millisecond); got != nil || err != nil {
		t.Fatalf("cleaned %v from a damaged file", got)
	}
}
