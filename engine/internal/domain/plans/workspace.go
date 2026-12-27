// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A launched plan's workspace: a worktree per repository on a new branch
// plan/<n>-<slug>, a lane per step with its own working copy, and a build
// folder, all under the plan's own folder <root>/plan-<n>-<id8>. The user's
// checkout is only read.

// WorkspaceLayout is what Start decides before the git work.
type WorkspaceLayout struct {
	// Directories are plan or step id → folder in the user's checkout.
	Directories map[string]string
	// LaneSlugs are step id → the slug of its lane's branch and folder.
	LaneSlugs map[string]string
	// Lanes are the ids that get a lane of their own,
	// whatever shares their repository: the rest work in the plan's worktree.
	Lanes map[string]bool
	// Base is the plan's own folder under the worktrees' root.
	Base string
	// Branch is the preferred plan branch; suffixed when taken.
	Branch string
	// PlanIDPrefix is the first 8 characters of the plan's id.
	PlanIDPrefix string
}

// NewWorkspaceLayout lays out p's workspace under root: the plan's folder
// plan-<n>-<id8>, its branch plan/<n>-<slug>.
func NewWorkspaceLayout(p *koewire.Plan, directories map[string]string, root string) WorkspaceLayout {
	prefix := p.ID
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}
	prefix = strings.ToLower(prefix)
	slugs := map[string]string{}
	return WorkspaceLayout{
		Directories:  directories,
		LaneSlugs:    slugs,
		Base:         filepath.Join(root, "plan-"+itoa(p.Number)+"-"+prefix),
		Branch:       "plan/" + itoa(p.Number) + "-" + Slug(p.Title),
		PlanIDPrefix: prefix,
	}
}

// Slug is the slug of a plan's title: folded (no diacritics, lower case), its
// first five alphanumeric words joined by hyphens.
func Slug(title string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, title)
	if err != nil {
		folded = title
	}
	pieces := strings.FieldsFunc(strings.ToLower(folded), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(pieces) > 5 {
		pieces = pieces[:5]
	}
	return strings.Join(pieces, "-")
}

// BranchCandidates are plan/<n>-<slug>, then with the plan's id, then
// numbered: branches a start could not undo must not block the next one.
func BranchCandidates(branch, idPrefix string) []string {
	out := []string{branch, branch + "-" + idPrefix}
	for i := 2; i <= 20; i++ {
		out = append(out, branch+"-"+idPrefix+"-"+strconv.Itoa(i))
	}
	return out
}

// laneRef is a step's lane: its repository and slug.
type laneRef struct{ stepID, root, slug string }

// WorktreeFolders are the folder names inside the plan's folder: one per
// repository (its folder's name) and per lane (<repo>-<lane slug>),
// numbered when two would be equal, so two repositories with the same
// folder name do not collide; "build" is never one.
func WorktreeFolders(roots []string, lanes []laneRef) (repos map[string]string, laneFolders map[string]string) {
	return worktreeFolders(roots, lanes, nil, nil)
}

// worktreeFolders is WorktreeFolders beside the folders a plan already has
// (taken), whose repositories' worktrees are named in known.
func worktreeFolders(roots []string, lanes []laneRef, taken []string, known map[string]string) (repos map[string]string, laneFolders map[string]string) {
	used := map[string]bool{"build": true}
	for _, name := range taken {
		used[name] = true
	}
	unique := func(name string) string {
		stem := name
		if stem == "" {
			stem = "repo"
		}
		candidate := stem
		for n := 2; used[candidate]; n++ {
			candidate = stem + "-" + strconv.Itoa(n)
		}
		used[candidate] = true
		return candidate
	}
	repos = map[string]string{}
	sorted := slices.Clone(roots)
	slices.Sort(sorted)
	for _, r := range sorted {
		repos[r] = unique(filepath.Base(r))
	}
	laneFolders = map[string]string{}
	ls := slices.Clone(lanes)
	slices.SortFunc(ls, func(a, b laneRef) int {
		if c := strings.Compare(a.root, b.root); c != 0 {
			return c
		}
		return strings.Compare(a.slug, b.slug)
	})
	for _, l := range ls {
		name := repos[l.root]
		if name == "" {
			name = known[l.root]
		}
		if name == "" {
			name = "repo"
		}
		laneFolders[l.stepID] = unique(name + "-" + l.slug)
	}
	return repos, laneFolders
}

// workspaceRepos are, for each step of layout (sorted by id), the
// root of its repository and its folder inside it, as git sees them.
func workspaceRepos(layout WorkspaceLayout) (stepIDs []string, repos, relatives map[string]string, err error) {
	repos = map[string]string{}
	relatives = map[string]string{}
	stepIDs = make([]string, 0, len(layout.Directories))
	for id := range layout.Directories {
		stepIDs = append(stepIDs, id)
	}
	slices.Sort(stepIDs)
	for _, id := range stepIDs {
		dir := layout.Directories[id]
		// git resolves symlinks in the root it returns, so the folder's
		// place inside the repository comes from git too, not from paths.
		root, ok := gitToplevel(dir)
		relative, ok2 := gitPrefix(dir)
		if !ok || !ok2 {
			return nil, nil, nil, rpc.New(koewire.RPCErrorCodeInvalidParams,
				"the folder ("+dir+") is not in a git repository")
		}
		repos[id] = root
		relatives[id] = relative
	}
	return stepIDs, repos, relatives, nil
}

// CreateWorkspace makes the plan's worktrees and lanes on new branches.
// When a step fails it undoes everything it created, so trying again
// starts from scratch; what an earlier start of the same plan left without
// undoing it (the engine stopped half-way) does not stand in the way. The
// user's checkouts are only read.
func CreateWorkspace(layout WorkspaceLayout, log *slog.Logger) (koewire.PlanRunInfo, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	// step → the user's repository root, and its folder inside it.
	stepIDs, repos, relatives, err := workspaceRepos(layout)
	if err != nil {
		return koewire.PlanRunInfo{}, err
	}
	var roots []string
	for _, id := range stepIDs {
		if !slices.Contains(roots, repos[id]) {
			roots = append(roots, repos[id])
		}
	}
	slices.Sort(roots)
	var laneSteps []string
	for _, id := range stepIDs {
		if layout.Lanes[id] {
			laneSteps = append(laneSteps, id)
		}
	}
	taken := func(candidate string) bool {
		for _, root := range roots {
			if gitBranchExists(candidate, root) {
				return true
			}
			for _, id := range laneSteps {
				if repos[id] == root && gitBranchExists(candidate+"-"+layout.LaneSlugs[id], root) {
					return true
				}
			}
		}
		return false
	}
	branch := ""
	for _, c := range BranchCandidates(layout.Branch, layout.PlanIDPrefix) {
		if !taken(c) {
			branch = c
			break
		}
	}
	if branch == "" {
		branch = layout.Branch + "-" + randomHex(4)
	}

	if err := clearAbandonedWorkspace(layout.Base, roots, log); err != nil {
		return koewire.PlanRunInfo{}, err
	}
	var lanes []laneRef
	for _, id := range laneSteps {
		lanes = append(lanes, laneRef{stepID: id, root: repos[id], slug: layout.LaneSlugs[id]})
	}
	repoFolders, laneFolders := WorktreeFolders(roots, lanes)

	build := filepath.Join(layout.Base, "build")
	info := koewire.PlanRunInfo{
		Branch:               branch,
		Worktrees:            []koewire.PlanWorktree{},
		ComponentDirectories: map[string]string{},
		ComponentWorktrees:   map[string]string{},
		BuildOutputRoot:      &build,
	}
	err = func() error {
		for _, root := range roots {
			name := repoFolders[root]
			if name == "" {
				name = "repo"
			}
			path := filepath.Join(layout.Base, name)
			// The user's branch is read before the worktree exists: it is
			// what the plan branch is integrated back into.
			wt := koewire.PlanWorktree{RepoRoot: root, Path: path}
			if b := gitCurrentBranch(root); b != "" {
				wt.BaseBranch = &b
			}
			if err := gitAddWorktree(root, path, branch, ""); err != nil {
				return err
			}
			info.Worktrees = append(info.Worktrees, wt)
		}
		for _, id := range stepIDs {
			root := repos[id]
			i := slices.IndexFunc(info.Worktrees, func(w koewire.PlanWorktree) bool { return w.RepoRoot == root })
			if i < 0 {
				continue
			}
			workPath := info.Worktrees[i].Path
			if slices.Contains(laneSteps, id) {
				slug := layout.LaneSlugs[id]
				folder := laneFolders[id]
				if folder == "" {
					folder = id
				}
				lane := koewire.PlanLane{
					ComponentID:     id,
					RepoRoot:        root,
					Path:            filepath.Join(layout.Base, folder),
					Branch:          branch + "-" + slug,
					IntegrationPath: workPath,
				}
				if err := gitAddWorktree(root, lane.Path, lane.Branch, branch); err != nil {
					return err
				}
				info.Lanes = append(info.Lanes, lane)
				workPath = lane.Path
			}
			dir := workPath
			if rel := relatives[id]; rel != "" {
				dir = filepath.Join(workPath, rel)
			}
			// A project folder with nothing committed yet (new, or only
			// in the user's checkout) is not in the worktree, and its
			// agents are launched inside it.
			if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a folder of the user's project
				return err
			}
			info.ComponentWorktrees[id] = workPath
			info.ComponentDirectories[id] = dir
		}
		return os.MkdirAll(build, 0o755) //nolint:gosec // a folder of the user's project
	}()
	if err != nil {
		logLeftovers(log, "failed start: left in place", UndoWorkspace(info))
		return koewire.PlanRunInfo{}, err
	}
	return info, nil
}

// ExtendWorkspace adds working copies for steps added after launch.
// The layout names the new steps (Directories) and the plan's folder
// (Base). It returns what it made, for AddWorkspace; when a step fails it
// undoes what it made and logs what it left to log. The user's checkouts
// are only read.
func ExtendWorkspace(run *koewire.PlanRunInfo, layout WorkspaceLayout, log *slog.Logger) (koewire.PlanRunInfo, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	stepIDs, repos, relatives, err := workspaceRepos(layout)
	if err != nil {
		return koewire.PlanRunInfo{}, err
	}
	var touched []string // the repositories it makes worktrees in
	for _, id := range stepIDs {
		touched = append(touched, repos[id])
	}
	if err := clearUnrecordedWorktrees(run, layout.Base, touched, log); err != nil {
		return koewire.PlanRunInfo{}, err
	}
	planWorktree := map[string]string{} // repository root → its plan worktree
	known := map[string]string{}        // repository root → that worktree's folder
	var taken []string
	for _, w := range run.Worktrees {
		planWorktree[w.RepoRoot] = w.Path
		known[w.RepoRoot] = filepath.Base(w.Path)
		taken = append(taken, filepath.Base(w.Path))
	}
	for _, l := range run.Lanes {
		taken = append(taken, filepath.Base(l.Path))
	}
	var roots []string
	for _, id := range stepIDs {
		root := repos[id]
		if _, ok := planWorktree[root]; !ok && !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	slices.Sort(roots)
	var lanes []laneRef
	for _, id := range stepIDs {
		root := repos[id]
		if layout.Lanes[id] {
			lanes = append(lanes, laneRef{stepID: id, root: root, slug: layout.LaneSlugs[id]})
		}
	}
	repoFolders, laneFolders := worktreeFolders(roots, lanes, taken, known)

	added := koewire.PlanRunInfo{
		Branch:               run.Branch,
		Worktrees:            []koewire.PlanWorktree{},
		ComponentDirectories: map[string]string{},
		ComponentWorktrees:   map[string]string{},
	}
	err = func() error {
		for _, root := range roots {
			wt := koewire.PlanWorktree{RepoRoot: root, Path: filepath.Join(layout.Base, repoFolders[root])}
			if b := gitCurrentBranch(root); b != "" {
				wt.BaseBranch = &b
			}
			if err := gitAddWorktree(root, wt.Path, run.Branch, ""); err != nil {
				return err
			}
			added.Worktrees = append(added.Worktrees, wt)
			planWorktree[root] = wt.Path
		}
		for _, id := range stepIDs {
			root := repos[id]
			workPath := planWorktree[root]
			if folder, ok := laneFolders[id]; ok {
				lane := koewire.PlanLane{
					ComponentID:     id,
					RepoRoot:        root,
					Path:            filepath.Join(layout.Base, folder),
					Branch:          run.Branch + "-" + layout.LaneSlugs[id],
					IntegrationPath: workPath,
				}
				if err := gitAddWorktree(root, lane.Path, lane.Branch, run.Branch); err != nil {
					return err
				}
				added.Lanes = append(added.Lanes, lane)
				workPath = lane.Path
			}
			dir := workPath
			if rel := relatives[id]; rel != "" {
				dir = filepath.Join(workPath, rel)
			}
			if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a folder of the user's project
				return err
			}
			added.ComponentWorktrees[id] = workPath
			added.ComponentDirectories[id] = dir
		}
		return nil
	}()
	if err != nil {
		logLeftovers(log, "failed step worktrees: left in place", UndoWorkspace(added))
		return koewire.PlanRunInfo{}, err
	}
	return added, nil
}

// AddWorkspace adds what ExtendWorkspace made to run.
func AddWorkspace(run *koewire.PlanRunInfo, added koewire.PlanRunInfo) {
	run.Worktrees = append(run.Worktrees, added.Worktrees...)
	run.Lanes = append(run.Lanes, added.Lanes...)
	if run.ComponentWorktrees == nil {
		run.ComponentWorktrees = map[string]string{}
	}
	if run.ComponentDirectories == nil {
		run.ComponentDirectories = map[string]string{}
	}
	for id, path := range added.ComponentWorktrees {
		run.ComponentWorktrees[id] = path
	}
	for id, dir := range added.ComponentDirectories {
		run.ComponentDirectories[id] = dir
	}
}

// workspaceBase is the plan's own folder: the parent of its build folder,
// else of its first worktree.
func workspaceBase(run *koewire.PlanRunInfo) string {
	if run.BuildOutputRoot != nil && *run.BuildOutputRoot != "" {
		return filepath.Dir(*run.BuildOutputRoot)
	}
	if len(run.Worktrees) > 0 {
		return filepath.Dir(run.Worktrees[0].Path)
	}
	return ""
}

// clearAbandonedWorkspace removes the plan's folder when it exists before
// its start: only an earlier start of this plan (still being defined, so no
// agent ever worked there) that stopped half-way leaves one. The worktrees
// the plan's repositories have in it go through git first. It returns each
// path it could not remove with its reason, and then the start must not go
// on.
func clearAbandonedWorkspace(base string, roots []string, log *slog.Logger) error {
	if _, err := os.Lstat(base); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	log.Warn("removing what an earlier start left", "path", base)
	var left []Leftover
	for _, root := range roots {
		paths, err := gitWorktreesIn(root, base)
		if err != nil {
			left = append(left, Leftover{Path: root, Err: err})
			continue
		}
		for _, path := range paths {
			if err := gitRemoveWorktree(root, path); err != nil {
				left = append(left, Leftover{Path: path, Err: err})
			}
		}
	}
	if len(left) == 0 {
		left = RemoveTree(base)
	}
	if err := leftoversError(left); err != nil {
		return fmt.Errorf("what an earlier start left in %s cannot be removed: %w", base, err)
	}
	return nil
}

// clearUnrecordedWorktrees removes the worktrees roots have under the
// plan's folder base that run does not record, with their branches: only
// an ExtendWorkspace whose result was never recorded (the engine stopped
// between git and the plan's save) leaves one, nothing has worked there,
// and it would make git refuse the same folder and branch on every later
// try. It returns each one it could not remove with git's reason, and then
// the extension must not go on.
func clearUnrecordedWorktrees(run *koewire.PlanRunInfo, base string, roots []string, log *slog.Logger) error {
	recorded := map[string]bool{}
	for _, w := range run.Worktrees {
		recorded[folderkey.Resolved(w.Path)] = true
	}
	for _, l := range run.Lanes {
		recorded[folderkey.Resolved(l.Path)] = true
	}
	slices.Sort(roots)
	roots = slices.Compact(roots)
	var left []Leftover
	for _, root := range roots {
		entries, err := gitWorktreeEntriesIn(root, base)
		if err != nil {
			left = append(left, Leftover{Path: root, Err: err})
			continue
		}
		for _, e := range entries {
			if recorded[folderkey.Resolved(e.path)] {
				continue
			}
			log.Warn("removing a worktree an interrupted run left unrecorded", "path", e.path, "branch", e.branch)
			if err := gitRemoveWorktree(root, e.path); err != nil {
				left = append(left, Leftover{Path: e.path, Err: err})
				continue
			}
			if e.branch == "" {
				continue
			}
			if err := gitDeleteNewBranch(e.branch, root); err != nil {
				left = append(left, Leftover{Path: root, Err: fmt.Errorf("branch %s not deleted: %w", e.branch, err)})
			}
		}
	}
	if err := leftoversError(left); err != nil {
		return fmt.Errorf("what an interrupted run left in %s cannot be removed: %w", base, err)
	}
	return nil
}

// UndoWorkspace undoes CreateWorkspace or ExtendWorkspace: nothing has
// worked there yet, so its new branches go too, and the plan's folder. A
// worktree git cannot remove keeps its branch. It returns each path it
// left with its reason.
func UndoWorkspace(run koewire.PlanRunInfo) []Leftover {
	var left []Leftover
	whole := true
	undo := func(repo, path, branch string) {
		if err := gitRemoveWorktree(repo, path); err != nil {
			left = append(left, Leftover{Path: path, Err: err})
			whole = false
			return
		}
		if err := gitDeleteNewBranch(branch, repo); err != nil {
			left = append(left, Leftover{Path: repo, Err: fmt.Errorf("branch %s not deleted: %w", branch, err)})
		}
	}
	for _, l := range run.Lanes {
		undo(l.RepoRoot, l.Path, l.Branch)
	}
	for _, w := range run.Worktrees {
		undo(w.RepoRoot, w.Path, run.Branch)
	}
	if run.BuildOutputRoot != nil && *run.BuildOutputRoot != "" {
		// The plan's folder holds the build folder and the worktrees; one git
		// could not remove stays as git knows it.
		folder := filepath.Dir(*run.BuildOutputRoot)
		if !whole {
			folder = *run.BuildOutputRoot
		}
		left = append(left, RemoveTree(folder)...)
	}
	return left
}

// id8 is the first 8 characters of an id, as the names of a plan's
// folders, refs and logs carry it.
func id8(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
