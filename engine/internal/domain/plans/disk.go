// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// The disk guard, so that a big plan fits on
// a 256–512 GB machine. A build that finds the disk full fails half-way and
// takes the rest of the machine with it (the agents, the app's transcripts,
// the other plans), so before a step agent
// starts the engine compares measured free space with measured growth, and
// keeps min_free_disk_gb free, the only margin:
//
//	free − reserve ≥ (still to write by the agents running on that disk) + its need
//
//   - A run's growth is its worktree's footprint (the worktree and its build
//     folder) when the agent ends minus the one when it started: what the
//     run left on the disk.
//   - An agent's need is the growth of the last run of its role in its
//     worktree; for a worktree's first run, the growth of the first run of
//     its role in a worktree of the same name in that repository, in an
//     earlier plan (growth.go); otherwise unknown. Nothing is added to it.
//   - A running agent has still to write its need minus what it wrote so
//     far, measured when a start decision needs it, at most once a minute
//     per worktree, in the background; until then, its whole need.
//   - An agent whose need is unknown starts when the others fit and no other
//     agent with an unknown need runs on that disk: its end records its
//     growth, so only a worktree's first build runs alone.
//
// The agents are grouped by the disk of their build folder: every plan's,
// of every project. When an agent does not fit and others run on its disk,
// the plan waits for disk (PlanDisk.waiting), and tries again at each
// agent's end, after each measurement and every minute (the space may be
// freed from outside); when nothing runs on that disk, the plan is paused,
// and Koe and the user are told why.
//
// What the guard does not see, on purpose: writes outside the plan's
// folders (a shared cache that grows, a tool that leaks a folder) and the
// peaks of a run that do not last show up in the free space at the next
// read. The reserve is there for them.
//
// The plan's folder is measured after each of its agents ends, in the
// background, for the Plan tab (PlanRunInfo.disk).

const (
	// progressEvery: what a running agent has written is measured at most
	// this often per worktree.
	progressEvery = time.Minute
	// diskRecheck: while a plan waits for disk it is scheduled again this
	// often, as space freed from outside wakes nothing else.
	diskRecheck = time.Minute
	// diskWaitAlertEvery is how often a plan that keeps waiting for disk
	// tells the user and Koe again: the wait ends by itself.
	diskWaitAlertEvery = time.Hour
)

// wtRole is a role's runs in a worktree.
type wtRole struct {
	wt   string
	role AgentRole
}

// diskClaim is what an agent allowed to start is expected to write, on the
// disk of its build folder (volume).
type diskClaim struct {
	need   uint64
	known  bool
	volume string
}

// diskProgress is what the running agent of a worktree had written when
// last measured.
type diskProgress struct {
	written uint64
	at      time.Time
}

// diskWait is a plan's wait for disk: the smallest need that did not fit,
// unknown when only agents never measured waited.
type diskWait struct {
	need  uint64
	known bool
}

// diskState is the scheduler's disk accounting, under rs.mu.
type diskState struct {
	// growth is what the last run of each role left in each worktree.
	growth map[wtRole]uint64
	// ended is each worktree's footprint as its last agent's end measured
	// it, while nothing started there since: the next agent's start.
	ended map[string]uint64
	// claims are what the agents allowed to start expect to write, by
	// worktree: they count while the worktree's agent prepares or runs.
	claims map[string]diskClaim
	// progress is what each worktree's running agent wrote so far, as last
	// measured; walking are the worktrees being measured for it.
	progress map[string]diskProgress
	walking  map[string]bool
	// measuring are the plans whose folder is being measured; again,
	// those to measure once more when that ends (an agent ended meanwhile).
	measuring, again map[string]bool
	// waiting are the plans with a ready step waiting for disk.
	waiting map[string]diskWait
	// told is when each plan's wait was last told.
	told map[string]time.Time
	// timer stops the next scheduling of the waiting plans (recheckDisk).
	timer func() bool
}

func (d *diskState) init() {
	if d.growth != nil {
		return
	}
	d.growth = map[wtRole]uint64{}
	d.ended = map[string]uint64{}
	d.claims = map[string]diskClaim{}
	d.progress = map[string]diskProgress{}
	d.walking = map[string]bool{}
	d.measuring = map[string]bool{}
	d.again = map[string]bool{}
	d.waiting = map[string]diskWait{}
	d.told = map[string]time.Time{}
}

// diskOn says whether the engine keeps watch on the disk.
func (rs *RunService) diskOn() bool {
	return rs.cfg.FreeSpace != nil && rs.cfg.Settings.MinFreeDisk() > 0
}

// buildDirFor is worktree wt's build folder in rec's plan.
func buildDirFor(rec *Record, wt string) string {
	root := ""
	if r := rec.Plan.Run.BuildOutputRoot; r != nil {
		root = *r
	}
	return filepath.Join(root, filepath.Base(wt))
}

// repoRootOf is the repository of the plan's worktree or lane wt.
func repoRootOf(run *koewire.PlanRunInfo, wt string) string {
	for _, l := range run.Lanes {
		if l.Path == wt {
			return l.RepoRoot
		}
	}
	for _, w := range run.Worktrees {
		if w.Path == wt {
			return w.RepoRoot
		}
	}
	return ""
}

// needOf is what an agent of role about to start in worktree wt of rec's
// plan is expected to write; false when it was never measured.
func (rs *RunService) needOf(rec *Record, wt string, role AgentRole) (uint64, bool) {
	rs.disk.init()
	if g, ok := rs.disk.growth[wtRole{wt, role}]; ok {
		return g, true
	}
	if e, ok := rs.growths.get(repoRootOf(rec.Plan.Run, wt), filepath.Base(wt), role); ok {
		return e.Bytes, true
	}
	return 0, false
}

// volumeOf is the disk of rec's build folder: "" when there is no way to
// tell disks apart, so that every agent counts on one disk.
func (rs *RunService) volumeOf(rec *Record) string {
	if rs.cfg.Volume == nil {
		return ""
	}
	path := ""
	if r := rec.Plan.Run.BuildOutputRoot; r != nil && *r != "" {
		path = *r
	} else if wts := allWorktreePaths(rec.Plan.Run); len(wts) > 0 {
		path = wts[0]
	}
	if path == "" {
		return ""
	}
	v, err := rs.cfg.Volume(existingAncestor(path))
	if err != nil {
		return ""
	}
	return v
}

// onDisk is what the agents preparing or running on volume, of every plan,
// have still to write (stillToWrite), how many of them have an unknown
// need, and whether any agent works there. An agent with no claim (started
// while the guard was off) counts as working on every disk, with nothing
// to write. What a running agent wrote is measured here when it is due.
func (rs *RunService) onDisk(volume string) (pending uint64, unknown int, busy bool) {
	rs.disk.init()
	count := func(wt string, c diskClaim, ok bool, j *runJob) {
		if !ok {
			busy = true
			return
		}
		if c.volume != volume {
			return
		}
		busy = true
		if !c.known {
			unknown++
			return
		}
		pending += rs.stillToWrite(wt, c.need, j)
	}
	seen := map[string]bool{}
	for _, j := range rs.runs {
		seen[j.worktree] = true
		count(j.worktree, j.claim, j.claimed, j)
	}
	for wt := range rs.preparing {
		if seen[wt] {
			continue
		}
		c, ok := rs.disk.claims[wt]
		count(wt, c, ok, nil)
	}
	return pending, unknown, busy
}

// stillToWrite is need less what job j, running in wt, has written so far:
// its whole need while that is not measured (it is about to start, its
// start is not measured yet, or it is being measured). A measurement older
// than progressEvery, or none, is taken again in the background.
func (rs *RunService) stillToWrite(wt string, need uint64, j *runJob) uint64 {
	if j == nil || !j.beforeOK || rs.disk.walking[wt] {
		return need
	}
	p, ok := rs.disk.progress[wt]
	if !ok || rs.cfg.Now().Sub(p.at) >= progressEvery {
		rs.measureProgress(j)
		return need
	}
	return need - min(p.written, need)
}

// measureProgress measures, in the background, what job j has written so
// far in its worktree, then schedules the plans again. The caller holds
// rs.mu.
func (rs *RunService) measureProgress(j *runJob) {
	if rs.stopping {
		return
	}
	wt, dir, before := j.worktree, j.buildDir, j.before
	rs.disk.walking[wt] = true
	rs.async(func() {
		now := footprint(wt, dir)
		rs.lock()
		defer rs.unlock()
		delete(rs.disk.walking, wt)
		if rs.runs[j.job.ID] != j {
			return
		}
		rs.disk.progress[wt] = diskProgress{written: now - min(before, now), at: rs.cfg.Now()}
		rs.pump(j.job.PlanID)
	})
}

// diskFree is the free space of the disk with least of it among rec's
// build folder and the agents' temporary folder, and that folder. False
// when none could be read: a disk whose space cannot be read stops
// nothing.
func (rs *RunService) diskFree(rec *Record) (uint64, string, bool) {
	var paths []string
	if r := rec.Plan.Run.BuildOutputRoot; r != nil && *r != "" {
		paths = append(paths, *r)
	} else {
		paths = append(paths, allWorktreePaths(rec.Plan.Run)...)
	}
	if rs.cfg.AgentTemp != "" {
		paths = append(paths, filepath.Dir(rs.cfg.AgentTemp))
	}
	var free uint64
	where, found := "", false
	for _, p := range paths {
		f, err := rs.cfg.FreeSpace(existingAncestor(p))
		if err != nil {
			continue
		}
		if !found || f < free {
			free, where, found = f, p, true
		}
	}
	return free, where, found
}

// existingAncestor is path or its nearest folder that exists: a plan's
// build folder is made with its first agent.
func existingAncestor(path string) string {
	for p := path; ; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil || p == filepath.Dir(p) {
			return p
		}
	}
}

// diskCheck is schedule's view of the disk for one plan: the free space is
// read once, when the first agent is about to start.
type diskCheck struct {
	rs   *RunService
	rec  *Record
	read bool
	ok   bool
	free uint64
	// where is the folder whose disk has least free space; volume, the
	// disk of the plan's build folder.
	where, volume string
	// waits: an agent did not fit; wait is the smallest need that did not.
	waits bool
	wait  diskWait
	// paused: not even one agent fit, and the plan was paused.
	paused bool
}

// fits says whether an agent of role may start in worktree wt now; when it
// may, what it is expected to write is claimed for it. When it may not and
// no agent works on its disk, the plan is paused (paused).
func (c *diskCheck) fits(wt string, role AgentRole) bool {
	rs := c.rs
	if !rs.diskOn() {
		return true
	}
	if !c.read {
		c.read = true
		c.free, c.where, c.ok = rs.diskFree(c.rec)
		c.volume = rs.volumeOf(c.rec)
	}
	need, known := rs.needOf(c.rec, wt, role)
	claim := diskClaim{need: need, known: known, volume: c.volume}
	if !c.ok {
		rs.disk.claims[wt] = claim
		return true
	}
	pending, unknown, busy := rs.onDisk(c.volume)
	minFree := rs.cfg.Settings.MinFreeDisk()
	if c.free >= minFree {
		avail := c.free - minFree
		if avail >= pending && (known && avail-pending >= need || !known && unknown == 0) {
			rs.disk.claims[wt] = claim
			return true
		}
	}
	if !busy {
		rs.pauseForDisk(c.rec, lowDisk{free: c.free, min: minFree, need: need, known: known, path: c.where})
		c.paused = true
		return false
	}
	if !c.waits || known && (!c.wait.known || need < c.wait.need) {
		c.wait = diskWait{need: need, known: known}
	}
	c.waits = true
	return false
}

// done records whether the plan waits for disk once schedule went through
// its steps: the Plan tab shows it, and the first time in a while the user
// and Koe hear it. A plan that waits is scheduled again in diskRecheck.
func (c *diskCheck) done() {
	rs := c.rs
	if c.paused {
		return
	}
	rs.disk.init()
	planID := c.rec.Plan.ID
	was, waited := rs.disk.waiting[planID]
	if !c.waits {
		// Also the need a pause for disk left, once resumed.
		d := c.rec.Plan.Run.Disk
		if waited || d != nil && (d.Waiting != nil || d.NeedBytes != nil) {
			delete(rs.disk.waiting, planID)
			rs.setPlanDisk(planID, func(d *koewire.PlanDisk) {
				d.Waiting, d.NeedBytes = nil, nil
			})
		}
		return
	}
	rs.disk.waiting[planID] = c.wait
	rs.recheckDisk()
	if waited && was == c.wait {
		return
	}
	free, wait := c.free, c.wait
	rs.setPlanDisk(planID, func(d *koewire.PlanDisk) {
		waiting := true
		d.Waiting, d.NeedBytes, d.FreeBytes = &waiting, nil, toInt64(free)
		if wait.known {
			d.NeedBytes = ptrInt64(wait.need)
		}
	})
	if last, ok := rs.disk.told[planID]; ok && rs.cfg.Now().Sub(last) < diskWaitAlertEvery {
		return
	}
	rs.disk.told[planID] = rs.cfg.Now()
	rs.log.Info("plan waits for disk: a ready step's build does not fit while others build", "plan", planID,
		"free_bytes", free, "need_bytes", wait.need, "need_known", wait.known, "min_bytes", rs.cfg.Settings.MinFreeDisk())
	rs.emit(RunEvent{Kind: RunDiskWait, PlanID: planID, Reason: diskWaitReason(free, wait, rs.cfg.Settings.MinFreeDisk())})
}

// recheckDisk schedules the launched plans again in diskRecheck, once,
// while one waits for disk. The caller holds rs.mu.
func (rs *RunService) recheckDisk() {
	if rs.disk.timer != nil || rs.stopping {
		return
	}
	rs.disk.timer = rs.afterFunc(diskRecheck, func() {
		rs.lock()
		defer rs.unlock()
		rs.disk.timer = nil
		if rs.stopping {
			return
		}
		// One pass schedules every launched plan.
		for p := range rs.disk.waiting {
			rs.pump(p)
			return
		}
	})
}

// stopDisk stops the recheck: the engine is stopping. The caller holds
// rs.mu.
func (rs *RunService) stopDisk() {
	if rs.disk.timer != nil {
		rs.disk.timer()
		rs.disk.timer = nil
	}
}

// afterFunc is RunConfig.AfterFunc, or time.AfterFunc.
func (rs *RunService) afterFunc(d time.Duration, fn func()) func() bool {
	if rs.cfg.AfterFunc != nil {
		return rs.cfg.AfterFunc(d, fn)
	}
	return time.AfterFunc(d, fn).Stop
}

// lowDisk is a disk without room for one agent's build: its free space,
// the minimum, the build's need (unknown when never measured) and the
// folder on it.
type lowDisk struct {
	free, min, need uint64
	known           bool
	path            string
}

// pauseForDisk pauses rec's plan because not even one agent fits on its
// disk: the agents already running finish their step and nothing new
// starts until it is resumed. The caller holds rs.mu.
func (rs *RunService) pauseForDisk(rec *Record, low lowDisk) {
	planID := rec.Plan.ID
	if _, err := rs.svc.store.Update(planID, func(r *Record) error {
		if s := r.Plan.Status; s != koewire.PlanStatusRunning && s != koewire.PlanStatusNeedsAttention {
			return errors.New("not running")
		}
		r.Plan.Status = koewire.PlanStatusPaused
		r.DiskPausedAt = rs.cfg.Now().UnixMilli()
		d := planDisk(r, rs.cfg.Settings.MinFreeDisk())
		d.FreeBytes, d.Waiting, d.NeedBytes = toInt64(low.free), nil, nil
		if low.known {
			d.NeedBytes = ptrInt64(low.need)
		}
		return nil
	}); err != nil {
		return
	}
	rs.disk.init()
	delete(rs.disk.waiting, planID)
	rs.forgetLoad(planID)
	rs.log.Warn("plan paused: not enough free disk to start a build", "plan", planID,
		"free_bytes", low.free, "need_bytes", low.need, "need_known", low.known, "min_bytes", low.min, "path", low.path)
	rs.emit(RunEvent{Kind: RunLowDisk, PlanID: planID, Reason: lowDiskReason(low)})
}

// planDisk is r's PlanDisk, made when missing; r is launched.
func planDisk(r *Record, minFree uint64) *koewire.PlanDisk {
	if r.Plan.Run.Disk == nil {
		r.Plan.Run.Disk = &koewire.PlanDisk{}
	}
	r.Plan.Run.Disk.MinFreeBytes = toInt64(minFree)
	return r.Plan.Run.Disk
}

// setPlanDisk changes the plan's PlanDisk; nothing when it is not launched.
func (rs *RunService) setPlanDisk(planID string, fn func(*koewire.PlanDisk)) {
	_, _ = rs.svc.store.Update(planID, func(r *Record) error {
		if r.Plan.Run == nil || !HoldsFolders(r.Plan.Status) {
			return errors.New("not launched")
		}
		fn(planDisk(r, rs.cfg.Settings.MinFreeDisk()))
		return nil
	})
}

// diskStart is the disk accounting of job j about to start: what the
// scheduler claimed for it, its build folder and, when the last agent's
// end measured it and nothing ran there since, its worktree's footprint at
// its start. It reports whether that footprint must be measured before the
// agent starts. The caller holds rs.mu.
func (rs *RunService) diskStart(j *runJob) (measure bool) {
	if !rs.diskOn() {
		return false
	}
	rs.disk.init()
	wt := j.worktree
	j.claim, j.claimed = rs.disk.claims[wt]
	delete(rs.disk.claims, wt)
	delete(rs.disk.progress, wt)
	rec, err := rs.svc.store.Get(j.job.PlanID)
	if err != nil || rec.Plan.Run == nil {
		return false
	}
	j.buildDir = buildDirFor(&rec, wt)
	if f, ok := rs.disk.ended[wt]; ok {
		delete(rs.disk.ended, wt)
		j.before, j.beforeOK = f, true
		return false
	}
	return true
}

// measureStart measures job j's worktree before its agent starts. Called
// outside rs.mu.
func (rs *RunService) measureStart(j *runJob) {
	f := footprint(j.worktree, j.buildDir)
	rs.lock()
	j.before, j.beforeOK = f, true
	rs.unlock()
}

// diskEnded measures what job j's run left, in the background: its growth
// becomes the next need of its role in its worktree and, for the first run
// of its role in that worktree, of the next plan's worktree of the same
// name. The worktree is held meanwhile, as for git work between two
// agents, so that its next agent starts from the measured figure; then the
// plans are scheduled again. A run whose process never started (ran
// false), or that the engine's shutdown stopped, measures nothing. The
// caller holds rs.mu.
func (rs *RunService) diskEnded(j *runJob, ran bool) {
	if !rs.diskOn() || !j.beforeOK || !ran || rs.stopping {
		return
	}
	planID, wt, dir, role, before := j.job.PlanID, j.worktree, j.buildDir, j.job.Role, j.before
	rs.hold(wt)
	rs.async(func() {
		after := footprint(wt, dir)
		growth := after - min(before, after)
		rs.lock()
		rs.disk.init()
		_, measured := rs.disk.growth[wtRole{wt, role}]
		rs.disk.growth[wtRole{wt, role}] = growth
		if !rs.working(wt) {
			rs.disk.ended[wt] = after
		}
		repo := ""
		if rec, err := rs.svc.store.Get(planID); err == nil && rec.Plan.Run != nil {
			repo = repoRootOf(rec.Plan.Run, wt)
		}
		now := rs.now()
		rs.unlock()
		if !measured && repo != "" {
			// A first run, unless the file has this very worktree's: the
			// engine restarted since its first run.
			if e, ok := rs.growths.get(repo, filepath.Base(wt), role); !ok || e.Path != wt {
				if err := rs.growths.put(repo, wt, role, growth, now); err != nil {
					rs.log.Warn("first run's growth not saved", "worktree", wt, "role", role, "err", err)
				}
			}
		}
		rs.lock()
		defer rs.unlock()
		rs.release(wt)
		rs.pump(planID)
	})
}

// working says an agent prepares or runs in worktree wt. The caller holds
// rs.mu.
func (rs *RunService) working(wt string) bool {
	if rs.preparing[wt] != "" {
		return true
	}
	for _, j := range rs.runs {
		if j.worktree == wt {
			return true
		}
	}
	return false
}

// measureDisk measures the plan's folder in the background: what it takes
// in all, for the Plan tab. Then the plans are scheduled again, as the
// free space may have grown. The caller holds rs.mu.
func (rs *RunService) measureDisk(planID string) {
	if !rs.diskOn() || rs.stopping {
		return
	}
	rs.disk.init()
	if rs.disk.measuring[planID] {
		rs.disk.again[planID] = true
		return
	}
	rec, err := rs.svc.store.Get(planID)
	if err != nil || rec.Plan.Run == nil || rec.Plan.Run.BuildOutputRoot == nil || *rec.Plan.Run.BuildOutputRoot == "" {
		return
	}
	root := *rec.Plan.Run.BuildOutputRoot
	rs.disk.measuring[planID] = true
	rs.async(func() {
		total := treeSize(filepath.Dir(root))
		free, freeErr := rs.cfg.FreeSpace(existingAncestor(root))
		rs.lock()
		defer rs.unlock()
		delete(rs.disk.measuring, planID)
		at := rs.now()
		rs.setPlanDisk(planID, func(d *koewire.PlanDisk) {
			d.UsedBytes, d.MeasuredAt = toInt64(total), &at
			if freeErr == nil {
				d.FreeBytes = toInt64(free)
			}
		})
		if rs.disk.again[planID] {
			delete(rs.disk.again, planID)
			rs.measureDisk(planID)
		}
		rs.pump(planID)
	})
}

// forgetDisk drops what was measured of a plan whose builds are gone: its
// worktrees build nothing more.
func (rs *RunService) forgetDisk(planID, root string) {
	rs.disk.init()
	folder := filepath.Dir(root) + string(filepath.Separator)
	in := func(wt string) bool { return strings.HasPrefix(wt, folder) }
	for k := range rs.disk.growth {
		if in(k.wt) {
			delete(rs.disk.growth, k)
		}
	}
	for wt := range rs.disk.ended {
		if in(wt) {
			delete(rs.disk.ended, wt)
		}
	}
	delete(rs.disk.waiting, planID)
	delete(rs.disk.told, planID)
}

// footprint is what worktree wt and its build folder dir take on the disk.
func footprint(wt, dir string) uint64 {
	return treeSize(wt) + treeSize(dir)
}

// treeSize is what the folder base takes: its regular files' sizes; links
// are not followed, and what cannot be read is left out.
func treeSize(base string) uint64 {
	var total uint64
	_ = filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != base {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += uint64(max(info.Size(), 0))
		return nil
	})
	return total
}

// lowDiskReason is the pause's reason, in the digest's words.
func lowDiskReason(low lowDisk) string {
	if !low.known {
		return fmt.Sprintf("only %s free on the disk of %s, under the %s kept free",
			gigabytes(low.free), low.path, gigabytes(low.min))
	}
	return fmt.Sprintf("only %s free on the disk of %s, and a build needs about %s on top of the %s kept free",
		gigabytes(low.free), low.path, gigabytes(low.need), gigabytes(low.min))
}

// diskWaitReason is the wait's reason, in the digest's words.
func diskWaitReason(free uint64, wait diskWait, minFree uint64) string {
	if !wait.known {
		return fmt.Sprintf("%s free, and its build was never measured: it starts once no other build never measured "+
			"runs on that disk and what the builds running may still write fits over the %s kept free",
			gigabytes(free), gigabytes(minFree))
	}
	return fmt.Sprintf("%s free, and its build needs about %s on top of the %s kept free and of what the builds running may still write",
		gigabytes(free), gigabytes(wait.need), gigabytes(minFree))
}

// gigabytes is n bytes as «12.3 GB» (decimal, as Finder counts).
func gigabytes(n uint64) string {
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// toInt64 is a byte count as the protocol carries it.
func toInt64(n uint64) int64 {
	if n > 1<<62 {
		return 1 << 62
	}
	return int64(n) //nolint:gosec // bounded above
}

func ptrInt64(n uint64) *int64 {
	v := toInt64(n)
	return &v
}
