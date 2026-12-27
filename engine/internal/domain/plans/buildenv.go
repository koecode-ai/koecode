// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// Where the plans' builds leave their output.
// The engine knows folders, not build tools: every step agent gets, set by the engine and not left to its prompt,
//
//   - KOECODE_BUILD_DIR: its worktree's folder under the plan's build
//     folder, outside the worktree, shared by the worktree's steps so builds
//     stay incremental, removed when the plan builds nothing more;
//   - a TMPDIR of its own (and TMP and TEMP on Windows, the system's
//     convention), removed when the agent ends, so whatever a script or the
//     agent puts in a temporary folder goes with it.
//
// Everything else is the user's own environment, as their terminal sees
// it: the shared caches stay where their tools put them. How a project's
// tools use the build folder is the project's to say, in its scripts and
// its instructions for agents. Nothing here removes anything outside a
// plan's folder or an agent's TMPDIR.

// AgentTempPrefix is the start of each agent's TMPDIR's name under the
// system's temporary folder for the engine whose state is in stateDir:
// kc-<8 hex of stateDir>, so an engine (or a test's) only ever sweeps its
// own agents' folders. Short, because Unix socket paths made under TMPDIR
// must fit in 104 bytes.
func AgentTempPrefix(stateDir string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(stateDir)))
	return filepath.Join(os.TempDir(), "kc-"+hex.EncodeToString(sum[:4]))
}

// jobTempDir is job id's TMPDIR: <prefix>-<8 hex of its id's hash> (the
// id's own first characters may be shared: time-ordered or the tests').
func jobTempDir(prefix, jobID string) string {
	sum := sha256.Sum256([]byte(jobID))
	return prefix + "-" + hex.EncodeToString(sum[:4])
}

// agentEnv makes job id's TMPDIR and returns the agent's environment and
// the TMPDIR ("" without a prefix). buildOutput is its worktree's build
// folder.
func agentEnv(prefix, jobID, buildOutput string) (env []string, tmp string, err error) {
	env = []string{"KOECODE_BUILD_DIR=" + buildOutput}
	if prefix == "" {
		return env, "", nil
	}
	tmp = jobTempDir(prefix, jobID)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, "", err
	}
	if runtime.GOOS == "windows" {
		return append(env, "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp), tmp, nil
	}
	// The trailing slash, as macOS sets TMPDIR.
	return append(env, "TMPDIR="+tmp+string(filepath.Separator)), tmp, nil
}

// removeJobTemp removes job id's TMPDIR, in the background, and logs what
// it left.
func (rs *RunService) removeJobTemp(jobID string) {
	if rs.cfg.AgentTemp == "" {
		return
	}
	dir := jobTempDir(rs.cfg.AgentTemp, jobID)
	rs.async(func() {
		logLeftovers(rs.log, "agent's temporary folder: left in place", RemoveTree(dir), "job", jobID)
	})
}

// sweepAgentTemps removes the TMPDIRs this engine's agents left when it
// stopped before they ended (none is running when the engine starts), and
// logs what it left.
func (rs *RunService) sweepAgentTemps() {
	if rs.cfg.AgentTemp == "" {
		return
	}
	parent, prefix := filepath.Dir(rs.cfg.AgentTemp), filepath.Base(rs.cfg.AgentTemp)+"-"
	entries, err := os.ReadDir(parent)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			rs.log.Warn("old agent temporary folders not swept: their folder cannot be read", "path", parent, "err", err)
		}
		return
	}
	var old []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			old = append(old, filepath.Join(parent, e.Name()))
		}
	}
	if len(old) == 0 {
		return
	}
	rs.async(func() {
		for _, dir := range old {
			logLeftovers(rs.log, "old agent temporary folder: left in place", RemoveTree(dir))
		}
	})
}

// dropBuildsWhenIdle removes the build folder of a plan that will build
// nothing more (aborted or completed) once none of its agents or git work
// is left: its build output is the bulk of a plan's disk, and its
// worktrees stay (the user reviews or integrates them). The caller holds
// rs.mu.
func (rs *RunService) dropBuildsWhenIdle(planID string) {
	rec, err := rs.svc.store.Get(planID)
	if err != nil || rec.Plan.Run == nil || rec.Plan.Run.BuildOutputRoot == nil || *rec.Plan.Run.BuildOutputRoot == "" {
		return
	}
	if s := rec.Plan.Status; s != koewire.PlanStatusAborted && s != koewire.PlanStatusCompleted {
		return
	}
	if rs.agentsOfPlan(planID) > 0 || rs.mergingIn(planID) {
		return
	}
	for _, p := range allWorktreePaths(rec.Plan.Run) {
		if rs.busy[p] > 0 || rs.preparing[p] != "" {
			return
		}
	}
	root := *rec.Plan.Run.BuildOutputRoot
	rs.forgetDisk(planID, root)
	rs.forgetLoad(planID)
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return
	}
	rs.log.Info("plan's build output removed: it builds nothing more", "plan", planID, "status", rec.Plan.Status, "path", root)
	rs.async(func() {
		logLeftovers(rs.log, "plan's build output: left in place", RemoveTree(root), "plan", planID)
	})
}
