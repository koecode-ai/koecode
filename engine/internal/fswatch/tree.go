// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
)

// kernel is a non-recursive watcher with one watch per folder: inotify
// through fsnotify on Linux (inotify_linux.go), a fake in the tests. The
// tree backend builds the recursive watch, the shared instance and the
// limits on top of it, the same on every system.
type kernel interface {
	// Add watches the entries of one folder. When the system limit is
	// exhausted the error matches syscall.ENOSPC.
	Add(path string) error
	// Remove stops watching a folder. An error is ignored.
	Remove(path string) error
	// Events delivers the changes, with the full path of the entry.
	Events() <-chan kevent
	// Errors delivers the failures; errOverflow means events were lost.
	Errors() <-chan error
	Close() error
}

// kop is what happened to a kevent's path.
type kop uint8

const (
	kChange kop = iota
	kCreate
	kRemove
	kRename
)

type kevent struct {
	Path string
	Op   kop
}

// errOverflow is the kernel's queue overflow (IN_Q_OVERFLOW): every Watch
// of the instance counts it as a change.
var errOverflow = errors.New("fswatch: kernel event queue overflowed")

// errStopped stops a walk whose Watch was closed meanwhile.
var errStopped = errors.New("fswatch: watch stopped")

// tree is the backend with one kernel instance for the whole Watcher,
// shared by all its Watches and multiplexed by path prefix. Each folder
// is registered once and counted: a folder that two Watches share (a
// nested repo) stays watched until both release it.
type tree struct {
	w    *Watcher
	open func() (kernel, error)

	mu      sync.Mutex
	k       kernel
	kerr    error // the instance could not be opened: every Watch polls
	refs    map[string]int
	watches map[*Watch]*treeWatch
	done    chan struct{}
}

// treeWatch is a Watch's state in the tree backend.
type treeWatch struct {
	paths    map[string]struct{} // folders this Watch holds
	degraded bool                // the limit ran out: no more folders
	// lost are the roots that were removed or moved away (rm -rf and a new
	// clone at the same path), by canonical path, each with the folder
	// watched for its return: its nearest ancestor that exists ("" when
	// none is held, until the next look). When the root is back it is
	// registered again.
	lost map[string]string
	// files are the single files, by canonical path, each with the folders
	// watched for it: its own and those above it that exist (seekFileLocked),
	// false for one that cannot be watched.
	files map[string]map[string]bool
}

func newTree(w *Watcher, open func() (kernel, error)) *tree {
	return &tree{w: w, open: open, refs: map[string]int{}, watches: map[*Watch]*treeWatch{}}
}

// instance opens the kernel watcher the first time; false when it cannot.
func (t *tree) instance() bool {
	if t.k != nil {
		return true
	}
	if t.kerr != nil {
		return false
	}
	k, err := t.open()
	if err != nil {
		t.kerr = err
		t.w.log.Warn("fswatch: cannot open the system file watcher; polling instead", "err", err)
		return false
	}
	t.k = k
	t.done = make(chan struct{})
	go t.loop(k, t.done)
	return true
}

func (t *tree) watch(wt *Watch) {
	t.mu.Lock()
	if !t.instance() {
		t.mu.Unlock()
		t.w.startPolling(wt)
		return
	}
	tw := &treeWatch{paths: map[string]struct{}{}, lost: map[string]string{}, files: map[string]map[string]bool{}}
	t.watches[wt] = tw
	t.mu.Unlock()
	go t.register(wt, tw)
}

// register walks the roots in order. A failure in an essential root moves
// the Watch to polling; ENOSPC elsewhere stops the walk and keeps what is
// registered (ModeDegraded).
func (t *tree) register(wt *Watch, tw *treeWatch) {
	defer wt.markReady()
	for i, r := range wt.roots {
		if r.file {
			if err := t.addFile(wt, tw, r.canon); err != nil {
				t.toPolling(wt, err)
				return
			}
			continue
		}
		essential := i < wt.spec.Essential
		err := t.walk(wt, tw, r.canon, essential)
		switch {
		case err == nil:
			continue
		case errors.Is(err, errStopped):
			return
		case essential:
			t.w.log.Warn("fswatch: cannot watch an essential folder; polling instead", "root", r.given, "err", err)
			t.drop(wt)
			t.w.startPolling(wt)
			return
		default: // ENOSPC
			t.degrade(wt, tw, r.given)
			return
		}
	}
	wt.setMode(ModeNative)
}

// walk registers dir and its sub-folders, minus the skipped ones. It
// returns errStopped when wt was closed, an ENOSPC error when the limit ran
// out, and, only for an essential root, any failure. A sub-folder that
// cannot be read (gone, no permission) is left out.
func (t *tree) walk(wt *Watch, tw *treeWatch, dir string, essential bool) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && essential {
				return err
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if p != dir && wt.skipCanon(p) {
			return filepath.SkipDir
		}
		if err := t.add(wt, tw, p); err != nil {
			if errors.Is(err, errStopped) || errors.Is(err, syscall.ENOSPC) {
				return err
			}
			if p == dir && essential {
				return err
			}
			return filepath.SkipDir
		}
		return nil
	})
}

// add registers one folder for wt, sharing it when another Watch has it.
func (t *tree) add(wt *Watch, tw *treeWatch, p string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.watches[wt] != tw || t.k == nil {
		return errStopped
	}
	if _, ok := tw.paths[p]; ok {
		return nil
	}
	if t.refs[p] == 0 {
		if err := t.k.Add(p); err != nil {
			return err
		}
	}
	t.refs[p]++
	tw.paths[p] = struct{}{}
	return nil
}

// addFile watches the folders of a single file for it.
func (t *tree) addFile(wt *Watch, tw *treeWatch, file string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.watches[wt] != tw {
		return errStopped
	}
	tw.files[file] = map[string]bool{}
	_, err := t.seekFileLocked(tw, file)
	return err
}

// seekFileLocked watches the folder of a single file of tw and every one above
// it, as far down as they exist: the kernel tells of a folder only that it
// moved or went, never that one above it did. moved is true when they are not
// the ones watched until now, so the file may have come or gone with them. An
// error is a folder the kernel refuses (the limit), or the nearest to the file,
// for whatever reason; one further up that cannot be read is left out.
func (t *tree) seekFileLocked(tw *treeWatch, file string) (moved bool, err error) {
	held := tw.files[file]
	for {
		way := foldersTo(filepath.Dir(file))
		same := true
		for p, watched := range held {
			if !slices.Contains(way, p) {
				same = false
				delete(held, p)
				if watched {
					t.releaseLocked(p)
				}
			}
		}
		for i, p := range way { // from the top: a folder that moves meanwhile is seen from the one above
			nearest := i == len(way)-1
			if watched, ok := held[p]; ok && (watched || !nearest) {
				continue
			}
			same = false
			err := t.holdLocked(p)
			if errors.Is(err, fs.ErrNotExist) {
				break // gone since it was looked at
			}
			if err != nil && (nearest || errors.Is(err, syscall.ENOSPC) || errors.Is(err, errStopped)) {
				return moved, err
			}
			held[p] = err == nil
		}
		// What was created before the kernel watched a folder sends
		// nothing: it is looked at again after each one.
		if same {
			return moved, nil
		}
		moved = true
	}
}

// foldersTo is dir and the folders above it, from the top, as far as they
// exist.
func foldersTo(dir string) []string {
	var way []string
	for p := existing(dir); ; p = filepath.Dir(p) {
		way = append(way, p)
		if p == filepath.Dir(p) {
			break
		}
	}
	slices.Reverse(way)
	return way
}

// degrade marks wt as out of folders and says so once in the log.
func (t *tree) degrade(wt *Watch, tw *treeWatch, root string) {
	t.mu.Lock()
	first := !tw.degraded
	tw.degraded = true
	t.mu.Unlock()
	wt.setMode(ModeDegraded)
	if first {
		t.w.log.Warn("fswatch: inotify watch limit reached; only part of the tree is watched (raise it with sysctl fs.inotify.max_user_watches)",
			"root", root)
	}
}

// drop releases every folder of wt and forgets it.
func (t *tree) drop(wt *Watch) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tw := t.watches[wt]
	if tw == nil {
		return
	}
	delete(t.watches, wt)
	for p := range tw.paths {
		t.releaseLocked(p)
	}
	for _, a := range tw.lost {
		if a != "" {
			t.releaseLocked(a)
		}
	}
	for _, held := range tw.files {
		for p, watched := range held {
			if watched {
				t.releaseLocked(p)
			}
		}
	}
}

func (t *tree) releaseLocked(p string) {
	n := t.refs[p] - 1
	if n > 0 {
		t.refs[p] = n
		return
	}
	delete(t.refs, p)
	if t.k != nil {
		_ = t.k.Remove(p)
	}
}

// unwatch releases wt's folders. Events already taken from the kernel may
// still reach wt.emit, which drops them once wt is closed.
func (t *tree) unwatch(wt *Watch) { t.drop(wt) }

func (t *tree) close() {
	t.mu.Lock()
	k, done := t.k, t.done
	t.k = nil
	t.refs = map[string]int{}
	t.watches = map[*Watch]*treeWatch{}
	t.mu.Unlock()
	if k != nil {
		_ = k.Close()
		<-done
	}
}

func (t *tree) loop(k kernel, done chan struct{}) {
	defer close(done)
	events, errs := k.Events(), k.Errors()
	for events != nil || errs != nil {
		select {
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			t.dispatch(ev)
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if errors.Is(err, errOverflow) {
				t.overflow()
				continue
			}
			t.w.log.Warn("fswatch: system file watcher error", "err", err)
		}
	}
}

// overflow tells every Watch that events were lost.
func (t *tree) overflow() {
	t.mu.Lock()
	watches := make([]*Watch, 0, len(t.watches))
	for wt := range t.watches {
		watches = append(watches, wt)
	}
	t.mu.Unlock()
	for _, wt := range watches {
		wt.emit(Event{Overflow: true})
	}
}

// dispatch routes a kernel event to the Watches whose roots hold it,
// forgets a folder that went away and registers a new one. It also looks
// for the lost roots the event may bring back.
func (t *tree) dispatch(ev kevent) {
	type target struct {
		wt *Watch
		tw *treeWatch
	}
	type found struct {
		target
		root string
	}
	var targets []target
	var back, moved []found
	failed := map[*Watch]error{}
	t.mu.Lock()
	// A Create of a folder that is held means the one held was replaced:
	// inotify does not report the removal of a watched folder when its
	// parent was watched only after it went (the folder watched for a lost
	// root), so the Create is all there is.
	if ev.Op != kChange {
		t.forgetLocked(ev.Path)
	}
	for wt, tw := range t.watches {
		if _, ok := wt.given(ev.Path); ok {
			targets = append(targets, target{wt, tw})
		}
		for root, a := range tw.lost {
			// Only what was dropped, or what is on the way to the root.
			if _, ok := under(root, ev.Path); !ok && a != "" {
				continue
			}
			ok, err := t.seekLocked(tw, root)
			if err != nil {
				failed[wt] = err
				break
			}
			if ok {
				back = append(back, found{target{wt, tw}, root})
			}
		}
		for file := range tw.files {
			// Only what is on the way to the file.
			if _, ok := under(filepath.Dir(file), ev.Path); !ok {
				continue
			}
			ok, err := t.seekFileLocked(tw, file)
			if err != nil {
				failed[wt] = err
				break
			}
			// A folder above it that came, went or moved is the file's change too.
			if ok || ev.Op != kChange {
				moved = append(moved, found{target{wt, tw}, file})
			}
		}
	}
	t.mu.Unlock()

	newDir := ev.Op == kCreate && isDir(ev.Path)
	for _, tg := range targets {
		tg.wt.emitPath(ev.Path)
		if newDir && tg.wt.grows(ev.Path) && !tg.wt.skipCanon(ev.Path) {
			go t.grow(tg.wt, tg.tw, ev.Path)
		}
	}
	for _, f := range back {
		go t.regrow(f.wt, f.tw, f.root)
	}
	for _, f := range moved {
		f.wt.emitPath(f.root)
	}
	for wt, err := range failed {
		t.toPolling(wt, err)
	}
}

// toPolling moves wt to polling: the folder of a file of it cannot be watched,
// or a root was removed and the folder above it cannot be watched for its
// return.
func (t *tree) toPolling(wt *Watch, err error) {
	if errors.Is(err, errStopped) {
		return
	}
	t.w.log.Warn("fswatch: cannot watch the folder of a file, or the one above a removed root; polling instead", "err", err)
	t.drop(wt)
	t.w.startPolling(wt)
}

// seekLocked looks for the lost root of tw: true when it is a folder
// again (it is no longer lost: the caller registers it); otherwise the
// nearest ancestor that exists is watched for it, so its Create (or that
// of a folder on the way) comes. An error is an ancestor the kernel
// refuses (the limit).
func (t *tree) seekLocked(tw *treeWatch, root string) (bool, error) {
	for {
		a := existing(root)
		held := tw.lost[root]
		if a == root {
			if held != "" {
				t.releaseLocked(held)
			}
			delete(tw.lost, root)
			return true, nil
		}
		if held == a {
			return false, nil
		}
		if err := t.holdLocked(a); err != nil {
			return false, err
		}
		if held != "" {
			t.releaseLocked(held)
		}
		tw.lost[root] = a
		// What was created before the kernel watched a sends nothing:
		// look again.
		if existing(root) == a {
			return false, nil
		}
	}
}

// holdLocked counts one more use of the folder p, watching it when it is
// the first.
func (t *tree) holdLocked(p string) error {
	if t.k == nil {
		return errStopped
	}
	if t.refs[p] == 0 {
		if err := t.k.Add(p); err != nil {
			return err
		}
	}
	t.refs[p]++
	return nil
}

// existing is p when it is a folder, else its nearest ancestor that is.
func existing(p string) string {
	for !isDir(p) {
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	return p
}

// regrow registers a root that came back, and reports it: what changed
// while it was gone (a new clone) was not seen. A root gone again before
// it registered is lost again.
func (t *tree) regrow(wt *Watch, tw *treeWatch, root string) {
	for {
		err := t.walk(wt, tw, root, false)
		if errors.Is(err, errStopped) {
			return
		}
		if errors.Is(err, syscall.ENOSPC) {
			given, _ := wt.given(root)
			t.degrade(wt, tw, given)
		}
		t.mu.Lock()
		if t.watches[wt] != tw {
			t.mu.Unlock()
			return
		}
		again := false
		_, held := tw.paths[root]
		_, lost := tw.lost[root]
		if !held && !lost && !isDir(root) { // not one the limit left out
			tw.lost[root] = ""
			again, err = t.seekLocked(tw, root)
		} else {
			err = nil
		}
		t.mu.Unlock()
		if err != nil {
			t.toPolling(wt, err)
			return
		}
		if !again {
			break
		}
	}
	wt.emitPath(root)
}

// grow registers a folder that appeared inside a Watch.
func (t *tree) grow(wt *Watch, tw *treeWatch, dir string) {
	t.mu.Lock()
	degraded := tw.degraded
	t.mu.Unlock()
	if degraded {
		return
	}
	if err := t.walk(wt, tw, dir, false); errors.Is(err, syscall.ENOSPC) {
		root, _ := wt.given(dir)
		t.degrade(wt, tw, root)
	}
}

// forgetLocked drops a folder that was removed or moved, and its
// sub-folders, from every Watch: the kernel no longer reports them under
// that path. A folder moved inside the tree comes back with its Create; a
// root that goes is lost (dispatch then watches its parent for it), and so
// is the folder watched for a lost root.
func (t *tree) forgetLocked(p string) {
	if _, ok := t.refs[p]; !ok {
		return
	}
	for q := range t.refs {
		if _, ok := under(q, p); ok {
			delete(t.refs, q)
			if t.k != nil {
				_ = t.k.Remove(q)
			}
		}
	}
	for wt, tw := range t.watches {
		for _, r := range wt.roots {
			if _, held := tw.paths[r.canon]; !held {
				continue
			}
			if _, ok := under(r.canon, p); ok {
				tw.lost[r.canon] = ""
			}
		}
		for root, a := range tw.lost {
			if _, ok := under(a, p); ok && a != "" {
				tw.lost[root] = ""
			}
		}
		for _, held := range tw.files {
			for q := range held {
				if _, ok := under(q, p); ok {
					delete(held, q)
				}
			}
		}
		for q := range tw.paths {
			if _, ok := under(q, p); ok {
				delete(tw.paths, q)
			}
		}
	}
}
