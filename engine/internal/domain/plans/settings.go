// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"os"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's settings of the plans' agents: concurrency and time limits,
// plus the root of the plans' worktrees (the same on macOS and Linux, a
// path without spaces). They live in
// <data>/plans/settings.json and are read when the engine starts.

// SettingsFileName is the settings' file inside the plans' folder.
const SettingsFileName = "settings.json"

// The settings' ranges and defaults.
const (
	AgentsPerProjectDefault = 3
	AgentsPerProjectMin     = 1
	AgentsPerProjectMax     = 6
	AgentsTotalDefault      = 6
	AgentsTotalMin          = 1
	AgentsTotalMax          = 12
	// MinFreeDiskGBDefault is the free disk, in GB, kept free: no step agent starts whose build would leave less
	// (disk.go); MinFreeDiskGBMax bounds the setting.
	MinFreeDiskGBDefault = 20
	MinFreeDiskGBMax     = 1000
)

// DefaultWorktreeRoot is where the plans' worktrees go, relative to the
// user's home: ~/KoeCode/Worktrees/plan-<n>-<id8>/<repo>, builds in
// …/build/<repo>, on macOS and Linux (paths without spaces).
const DefaultWorktreeRoot = "KoeCode/Worktrees"

// Settings is the settings' file. A zero (or missing) value is the default; a
// value out of range is brought into it.
type Settings struct {
	// AgentsPerProject are the agents running at once in
	// the plans of one project (1–6, 3).
	AgentsPerProject int `json:"agents_per_project,omitempty"`
	// AgentsTotal is the ceiling across every project (1–12, 6).
	AgentsTotal int `json:"agents_total,omitempty"`
	// AgentTimeoutMinutes is each agent's limit of time
	// awake when the plan has none of its own (15 min–12 h, 60).
	AgentTimeoutMinutes int `json:"agent_timeout_minutes,omitempty"`
	// WorktreeRoot is the folder of the plans' worktrees: absolute, or
	// "~/…"; empty is ~/KoeCode/Worktrees.
	WorktreeRoot string `json:"worktree_root,omitempty"`
	// MinFreeDiskGB is the free disk, in GB (10^9 bytes), the disk guard
	// keeps: its only margin (1–1000, 20); negative turns the guard off
	// (the tests' engines). A build_estimate_gb that older engines had in
	// the file is read and ignored.
	MinFreeDiskGB int `json:"min_free_disk_gb,omitempty"`
}

func clampSetting(v, def, lo, hi int) int {
	if v == 0 {
		return def
	}
	return min(max(v, lo), hi)
}

// MaxAgentsPerProject is AgentsPerProject in its range.
func (s Settings) MaxAgentsPerProject() int {
	return clampSetting(s.AgentsPerProject, AgentsPerProjectDefault, AgentsPerProjectMin, AgentsPerProjectMax)
}

// MaxAgentsTotal is AgentsTotal in its range.
func (s Settings) MaxAgentsTotal() int {
	return clampSetting(s.AgentsTotal, AgentsTotalDefault, AgentsTotalMin, AgentsTotalMax)
}

// MinFreeDisk is MinFreeDiskGB in bytes, in its range; 0 when the check
// is off.
func (s Settings) MinFreeDisk() uint64 {
	if s.MinFreeDiskGB < 0 {
		return 0
	}
	gb := clampSetting(s.MinFreeDiskGB, MinFreeDiskGBDefault, 1, MinFreeDiskGBMax)
	return uint64(gb) * 1_000_000_000 //nolint:gosec // gb is clamped to 1–1000
}

// AgentTimeoutMinutesFor is the time limit of p's agents: the plan's own,
// else the setting.
func (s Settings) AgentTimeoutMinutesFor(p *koewire.Plan) int {
	if p != nil && p.AgentTimeoutMinutes != nil {
		return int(*p.AgentTimeoutMinutes)
	}
	return clampSetting(s.AgentTimeoutMinutes, AgentTimeoutDefault, AgentTimeoutMin, AgentTimeoutMax)
}

// AgentTimeoutFor is AgentTimeoutMinutesFor as a duration (time awake).
func (s Settings) AgentTimeoutFor(p *koewire.Plan) time.Duration {
	return time.Duration(s.AgentTimeoutMinutesFor(p)) * time.Minute
}

// Worktrees is the root of the plans' worktrees, absolute: WorktreeRoot
// with "~" expanded, or ~/KoeCode/Worktrees when it is empty or relative.
func (s Settings) Worktrees() string {
	root := platform.ExpandHome(s.WorktreeRoot)
	if root != "" && filepath.IsAbs(root) {
		return filepath.Clean(root)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.TempDir()
	}
	return filepath.Join(home, DefaultWorktreeRoot)
}

// LoadSettings reads the settings in dir/settings.json: the defaults when
// the file is missing; an unreadable one is moved aside (recovered is its
// new path) and the defaults apply.
func LoadSettings(dir string) (s Settings, recovered string, err error) {
	f, recovered, err := jsonfile.Open[Settings](filepath.Join(dir, SettingsFileName), jsonfile.Options[Settings]{})
	if err != nil {
		return Settings{}, "", err
	}
	return f.Snapshot(), recovered, nil
}
