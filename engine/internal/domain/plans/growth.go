// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"cmp"
	"path/filepath"
	"slices"
	"sync"

	"koecode.ai/engine/internal/jsonfile"
)

// GrowthFileName is the file of the first runs' growths, in the plans'
// state folder (RunConfig.BuildGrowth). It is the engine's alone: no
// client reads it.
const GrowthFileName = "build-growth.json"

// maxGrowthEntries bounds the file: the oldest entries go first.
const maxGrowthEntries = 200

// buildGrowths is what the first run of each role left on the disk in a
// worktree, by repository and worktree name: a worktree's name comes from
// its repository and lane, so the next plan's worktree of the same
// lane has the same one, and its first run starts from this figure.
type buildGrowths struct {
	Entries []growthEntry `json:"entries"`
}

type growthEntry struct {
	// Repo is the repository's root and Worktree the worktree's name.
	Repo     string    `json:"repo"`
	Worktree string    `json:"worktree"`
	Role     AgentRole `json:"role"`
	// Path is the worktree that measured it: a later run in that same
	// worktree is not a first run, also after an engine restart.
	Path  string `json:"path"`
	Bytes uint64 `json:"bytes"`
	// MeasuredAt is when, in Unix milliseconds.
	MeasuredAt int64 `json:"measured_at"`
}

// growthStore keeps buildGrowths in its file, or in memory without one.
// Safe for concurrent use.
type growthStore struct {
	file *jsonfile.File[buildGrowths]
	mu   sync.Mutex
	mem  buildGrowths
}

// openGrowths opens path's growths ("" keeps them in memory); an
// unreadable file is moved aside (recovered) and they start empty.
func openGrowths(path string) (g *growthStore, recovered string, err error) {
	g = &growthStore{}
	if path == "" {
		return g, "", nil
	}
	g.file, recovered, err = jsonfile.Open[buildGrowths](path, jsonfile.Options[buildGrowths]{})
	return g, recovered, err
}

func (g *growthStore) view(fn func(*buildGrowths)) {
	if g.file != nil {
		g.file.View(fn)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	fn(&g.mem)
}

// get is the entry of a worktree named name in repo, for role.
func (g *growthStore) get(repo, name string, role AgentRole) (e growthEntry, ok bool) {
	g.view(func(v *buildGrowths) {
		for _, x := range v.Entries {
			if x.Repo == repo && x.Worktree == name && x.Role == role {
				e, ok = x, true
				return
			}
		}
	})
	return e, ok
}

// put records the first run of role in worktree path of repo, replacing
// the entry of an earlier plan's.
func (g *growthStore) put(repo, path string, role AgentRole, bytes uint64, at int64) error {
	e := growthEntry{Repo: repo, Worktree: filepath.Base(path), Role: role, Path: path, Bytes: bytes, MeasuredAt: at}
	apply := func(v *buildGrowths) {
		v.Entries = slices.DeleteFunc(v.Entries, func(x growthEntry) bool {
			return x.Repo == e.Repo && x.Worktree == e.Worktree && x.Role == e.Role
		})
		v.Entries = append(v.Entries, e)
		if n := len(v.Entries) - maxGrowthEntries; n > 0 {
			slices.SortStableFunc(v.Entries, func(a, b growthEntry) int { return cmp.Compare(a.MeasuredAt, b.MeasuredAt) })
			v.Entries = slices.Delete(v.Entries, 0, n)
		}
	}
	if g.file != nil {
		return g.file.Update(func(v *buildGrowths) error {
			apply(v)
			return nil
		})
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	apply(&g.mem)
	return nil
}
