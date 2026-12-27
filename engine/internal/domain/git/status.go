// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package git

import (
	"bytes"
	"path/filepath"
	"slices"
	"sync"

	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// git.status: the state of each changed file of the scope: status
// --porcelain=v1 in each of the scope's repositories (in the scope's folder
// itself when it has none), merged, by absolute path. A folder that is not a
// repository adds nothing. A repository git fails in is logged and the others
// are given; when it fails in every one the call does. It is read with -z, so paths come as they
// are (not quoted).
func (s *service) status(c rpc.Call, p *koewire.GitStatusParams) (*koewire.GitStatusResult, error) {
	sc, err := s.scope(p.SessionID, p.ProjectID)
	if err != nil {
		return nil, err
	}
	dirs := []string{sc.Root}
	repos := resolveRepos(sc.Root)
	if len(repos) > 0 {
		dirs = dirs[:0]
		for _, r := range repos {
			dirs = append(dirs, r.Root)
		}
	}

	outs := make([]gitexec.Output, len(dirs))
	errs := make([]error, len(dirs))
	var wg sync.WaitGroup
	for i, dir := range dirs {
		wg.Go(func() {
			outs[i], errs[i] = s.git.Run(c.Ctx, gitexec.Read, dir, 0, nil, "status", "--porcelain=v1", "-z")
		})
	}
	wg.Wait()

	statuses := map[string]koewire.GitFileStatus{}
	var bad []error
	for i, dir := range dirs {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if outs[i].Code == 0 {
			parseStatus(outs[i].Stdout, dir, statuses)
		} else if len(repos) > 0 {
			err := failed(outs[i])
			s.log.Warn("git status failed", "repo", dir, "err", err)
			bad = append(bad, err)
		}
	}
	if len(bad) > 0 && len(bad) == len(dirs) {
		return nil, bad[0]
	}
	return &koewire.GitStatusResult{Statuses: fitStatuses(statuses, rpc.Room(c.ResultBudget, resultOverhead))}, nil
}

// parseStatus adds to into what status --porcelain=v1 -z wrote in dir: one
// "XY path" per entry, followed by the original path for a rename or a
// copy. Paths are relative to the repository.
func parseStatus(out []byte, dir string, into map[string]koewire.GitFileStatus) {
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 || f[2] != ' ' {
			continue
		}
		x, y := f[0], f[1]
		if x == '#' && y == '#' {
			continue // --branch header
		}
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			i++ // the original path
		}
		into[filepath.Join(dir, clean(f[3:]))] = classify(x, y)
	}
}

// classify is the most "active" state of a file changed in the index (x) and
// in the working tree (y): conflicted > untracked > ignored > deleted >
// renamed > modified > added.
func classify(x, y byte) koewire.GitFileStatus {
	switch {
	case x == 'U' || y == 'U' || x == 'A' && y == 'A' || x == 'D' && y == 'D':
		return koewire.GitFileStatusConflicted
	case x == '?' && y == '?':
		return koewire.GitFileStatusUntracked
	case x == '!' && y == '!':
		return koewire.GitFileStatusIgnored
	case x == 'D' || y == 'D':
		return koewire.GitFileStatusDeleted
	case x == 'R' || y == 'R':
		return koewire.GitFileStatusRenamed
	case x == 'M' || y == 'M':
		return koewire.GitFileStatusModified
	case x == 'A':
		return koewire.GitFileStatusAdded
	}
	return koewire.GitFileStatusModified
}

// fitStatuses keeps the statuses that fit in room, by path order (a
// result has no flag for it: the client only colours fewer files).
func fitStatuses(m map[string]koewire.GitFileStatus, room int) map[string]koewire.GitFileStatus {
	used := 5
	for path, st := range m {
		used += rpc.TextCost(path) + rpc.TextCost(string(st)) + 1
	}
	if used <= room {
		return m
	}
	paths := make([]string, 0, len(m))
	for path := range m {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	out := map[string]koewire.GitFileStatus{}
	used = 5
	for _, path := range paths {
		used += rpc.TextCost(path) + rpc.TextCost(string(m[path])) + 1
		if used > room {
			break
		}
		out[path] = m[path]
	}
	return out
}
