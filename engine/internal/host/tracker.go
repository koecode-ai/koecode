// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
)

// TrackerFile is the name of the file, in the engine's state directory, that
// lists the process groups the engine started.
const TrackerFile = "processes.json"

// Group is one process group in the tracker file.
type Group struct {
	PGID int `json:"pgid"`
	// Start is the leader's start time (platform.ProcInfo.Start): a live
	// pid with another start time is a different process that reused it.
	Start uint64 `json:"start"`
	Label string `json:"label,omitempty"`
	// Owner and Slot say whose terminal the group is.
	Owner *Owner `json:"owner,omitempty"`
	Slot  string `json:"slot,omitempty"`
}

type trackerFile struct {
	Groups []Group `json:"groups"`
}

// Tracker records the process groups the engine has running in a file of the
// data directory, so that the next run cleans up what a run that died left
// behind. On Linux Pdeathsig already ends the direct children; on macOS this
// is the only cleanup, and on both it catches their descendants.
//
// A nil *Tracker is valid and records nothing.
type Tracker struct {
	mu     sync.Mutex
	path   string
	live   map[int]Group
	stale  []Group // left by an earlier run, until CleanupStale
	logErr func(error)
}

// OpenTracker reads the tracker file in dir. The groups it lists belong to
// an earlier run; CleanupStale ends them.
func OpenTracker(dir string) (*Tracker, error) {
	t := &Tracker{path: filepath.Join(dir, TrackerFile), live: map[int]Group{}}
	data, err := os.ReadFile(t.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		var f trackerFile
		// A damaged file only means there is nothing reliable to clean.
		if json.Unmarshal(data, &f) == nil {
			t.stale = f.Groups
		}
	}
	return t, nil
}

// OnError sets where write failures of the tracker file are reported (they
// never stop a process from starting).
func (t *Tracker) OnError(fn func(error)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.logErr = fn
	t.mu.Unlock()
}

// CleanupStale ends the process groups an earlier run left, with the other
// processes of their sessions: SIGHUP and SIGTERM, then SIGKILL after
// grace. A leader that is alive must have the recorded start time
// (otherwise its pid was reused and it is left alone); a group or session
// whose leader is gone but that still has members is ended too, since a pid
// is never reused while a process group or session with that id exists. It
// returns the groups it signalled, and the ending's error
// (platform.SurvivorsError: groups still there after SIGKILL).
func (t *Tracker) CleanupStale(grace time.Duration) ([]int, error) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	stale := t.stale
	t.stale = nil
	t.mu.Unlock()

	var ended []int
	var trees []*platform.ProcTree
	for _, g := range stale {
		if g.PGID > 1 && ownedGroup(g) {
			ended = append(ended, g.PGID)
			trees = append(trees, platform.AdoptTree(g.PGID))
		}
	}
	err := platform.EndTrees(trees, time.Now().Add(grace))
	t.mu.Lock()
	t.saveLocked()
	t.mu.Unlock()
	return ended, err
}

// ownedGroup reports whether g is still the group the earlier run started.
func ownedGroup(g Group) bool {
	info, err := platform.ProcessInfo(g.PGID)
	if err == nil {
		return info.Start == g.Start
	}
	return platform.AdoptTree(g.PGID).Alive()
}

// Add records g (its Start is read from the system when zero) and returns
// it as recorded.
func (t *Tracker) Add(g Group) Group {
	if g.Start == 0 {
		if info, err := platform.ProcessInfo(g.PGID); err == nil {
			g.Start = info.Start
		}
	}
	if t == nil {
		return g
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.live[g.PGID] = g
	t.saveLocked()
	return g
}

// Remove forgets the group led by pid once it is gone.
func (t *Tracker) Remove(pid int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.live[pid]; !ok {
		return
	}
	delete(t.live, pid)
	t.saveLocked()
}

// Live returns the groups of this run that are still recorded, by pgid.
func (t *Tracker) Live() []Group {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return sortedGroups(t.live)
}

func sortedGroups(m map[int]Group) []Group {
	out := make([]Group, 0, len(m))
	for _, g := range m {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PGID < out[j].PGID })
	return out
}

// saveLocked writes the live groups, plus the stale ones not cleaned yet so
// that a crash before CleanupStale does not lose them.
func (t *Tracker) saveLocked() {
	f := trackerFile{Groups: append(append([]Group{}, t.stale...), sortedGroups(t.live)...)}
	sort.SliceStable(f.Groups, func(i, j int) bool { return f.Groups[i].PGID < f.Groups[j].PGID })
	data, err := json.MarshalIndent(f, "", "  ")
	if err == nil {
		err = platform.WriteFileAtomic(t.path, data)
	}
	if err != nil && t.logErr != nil {
		t.logErr(err)
	}
}
