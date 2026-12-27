// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package fswatch is a generic file watcher: it
// watches folders recursively, or single files, and reports that something
// changed. It knows nothing of git nor of the engine: the caller gives the
// roots, a predicate for what to ignore and the files to poll when the
// system watcher is not available.
//
// Backends:
//   - macOS with cgo: one FSEvents stream per Watch (fsevents_darwin.go);
//   - Linux: one inotify instance for the whole Watcher, through fsnotify,
//     one kernel watch per folder (inotify_linux.go, tree.go); a root that
//     is removed or moved away is watched for from the nearest folder above
//     it, and registered again when it comes back (a new clone); a single
//     file is watched from its folder and every one above it;
//   - Windows: ReadDirectoryChangesW, recursive, one handle per root and
//     one completion port for the whole Watcher (rdcw_windows.go); a root
//     that is removed or moved away is watched for from the folder above
//     it, as on Linux;
//   - anything else, or when the essential roots cannot be registered:
//     polling with stat every interval (poll.go).
package fswatch

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"
)

// DefaultPollInterval is how often the polling mode compares its files.
const DefaultPollInterval = time.Second

// Options configure a Watcher.
type Options struct {
	// Log gets the warnings (discarded when nil): an exhausted inotify
	// limit, a failed stream.
	Log *slog.Logger
	// PollInterval is the polling period (DefaultPollInterval when zero).
	PollInterval time.Duration
}

// Spec is what one Watch observes.
type Spec struct {
	// Roots are watched recursively, in this order: the backends that
	// register folder by folder (Linux) register the first roots first,
	// because the kernel limit can run out midway.
	Roots []string
	// Files are single files, each watched by its name in its folder: it
	// is created, written, removed, or replaced by another one that takes
	// its name (a save through a temporary file and a rename), and nothing
	// else of that folder is reported. The links on the way to the folder
	// are resolved when the Watch starts; one in the file's own place is
	// not followed: it is what is watched. Neither the file nor its folder
	// need exist yet. One given twice is
	// watched once, and reported by the first.
	Files []string
	// Essential is how many of the leading Roots must register in full.
	// When one of them fails, the Watch drops the system watcher and polls
	// Poll instead (ModePolling).
	Essential int
	// Skip reports whether a path is ignored: its events are dropped and,
	// when it is a folder, the backends that walk the tree do not descend
	// into it. Roots themselves are never skipped. Paths are absolute and
	// spelled under the root as given in Roots. It is called from the
	// backends' goroutines: it must be cheap and safe for concurrent use.
	// Nil skips nothing.
	Skip func(path string) bool
	// Poll lists what the polling mode compares every interval (modification
	// time, size and inode). A folder in the list counts with all its
	// sub-folders (not its files): adding or renaming a file inside changes
	// its folder. Files are always polled in that mode.
	Poll []string
}

// Event says that something changed.
type Event struct {
	// Path is what changed, under the root as given in Spec.Roots. Empty
	// when Overflow is set.
	Path string
	// Overflow means the system dropped events: anything may have changed.
	Overflow bool
}

// Mode is how a Watch is observing, once registered.
type Mode int

const (
	// ModeStarting is the mode until the registration finishes.
	ModeStarting Mode = iota
	// ModeNative watches the whole tree with the system watcher.
	ModeNative
	// ModeDegraded watches the essential roots and part of the rest: the
	// system limit ran out (Linux ENOSPC).
	ModeDegraded
	// ModePolling compares Spec.Poll every interval.
	ModePolling
)

func (m Mode) String() string {
	switch m {
	case ModeNative:
		return "native"
	case ModeDegraded:
		return "degraded"
	case ModePolling:
		return "polling"
	}
	return "starting"
}

// eventBuffer is how many events wait for the consumer before new ones are
// dropped: a pending event already says that something changed.
const eventBuffer = 16

// backend is one way to watch. watch starts the registration of w and
// must not block on it (it calls w.markReady when done); unwatch stops w
// and frees what it held. A backend goroutine may still call w.emit after
// unwatch: emit drops events once w is closed.
type backend interface {
	watch(w *Watch)
	unwatch(w *Watch)
	close()
}

// Watcher creates Watches. A Watcher shares system resources among them
// (on Linux, one inotify instance), so the engine needs only one.
type Watcher struct {
	opts Options
	log  *slog.Logger

	mu      sync.Mutex
	be      backend
	poll    *poller
	watches map[*Watch]struct{}
	closed  bool
}

// ErrClosed is returned by Watch once the Watcher is closed.
var ErrClosed = errors.New("fswatch: watcher closed")

// New returns a Watcher with the backend of this system.
func New(opts Options) *Watcher {
	w := newWatcher(opts)
	w.be = newSystemBackend(w)
	return w
}

func newWatcher(opts Options) *Watcher {
	if opts.PollInterval <= 0 {
		opts.PollInterval = DefaultPollInterval
	}
	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	w := &Watcher{opts: opts, log: log, watches: map[*Watch]struct{}{}}
	w.poll = newPoller(opts.PollInterval)
	return w
}

// Watch starts observing spec. It returns at once: the registration runs
// in the background (Ready says when it ends), and the events come on
// Events until Close.
func (w *Watcher) Watch(spec Spec) (*Watch, error) {
	if len(spec.Roots)+len(spec.Files) == 0 {
		return nil, errors.New("fswatch: nothing to watch")
	}
	if spec.Essential > len(spec.Roots) {
		spec.Essential = len(spec.Roots)
	}
	wt := &Watch{
		spec:   spec,
		owner:  w,
		events: make(chan Event, eventBuffer),
		ready:  make(chan struct{}),
	}
	for _, r := range spec.Roots {
		given := filepath.Clean(r)
		canon := given
		if c, err := filepath.EvalSymlinks(given); err == nil {
			canon = c
		}
		// A named pipe, a socket or a device is never watched: FSEvents
		// opens its roots, and the open of a pipe with no writer blocks.
		if fi, err := os.Lstat(canon); err == nil && fi.Mode()&(fs.ModeType&^(fs.ModeDir|fs.ModeSymlink)) != 0 {
			return nil, fmt.Errorf("fswatch: %s is not a folder nor a file", given)
		}
		wt.roots = append(wt.roots, root{given: given, canon: canon})
	}
	for _, f := range spec.Files {
		given := filepath.Clean(f)
		r := root{given: given, canon: canonFile(given), file: true}
		// Once each: the backends keep what they hold for a file by its path.
		if !slices.ContainsFunc(wt.roots, func(o root) bool { return o.file && o.canon == r.canon }) {
			wt.roots = append(wt.roots, r)
		}
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil, ErrClosed
	}
	w.watches[wt] = struct{}{}
	be := w.be
	w.mu.Unlock()
	if be == nil {
		w.startPolling(wt)
	} else {
		be.watch(wt)
	}
	return wt, nil
}

// Close stops every Watch and frees the system resources.
func (w *Watcher) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	watches := make([]*Watch, 0, len(w.watches))
	for wt := range w.watches {
		watches = append(watches, wt)
	}
	w.mu.Unlock()
	for _, wt := range watches {
		wt.Close()
	}
	if w.be != nil {
		w.be.close()
	}
	w.poll.close()
}

// startPolling switches wt to the polling mode (or starts it there).
func (w *Watcher) startPolling(wt *Watch) {
	wt.setMode(ModePolling)
	w.poll.add(wt)
	wt.markReady()
}

// canonFile is p with the links of its folder resolved, and its own name as
// it is. The part of the folder that does not exist stays as given.
func canonFile(p string) string {
	dir, rest := filepath.Dir(p), filepath.Base(p)
	for {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		up := filepath.Dir(dir)
		if up == dir {
			return p
		}
		dir, rest = up, filepath.Join(filepath.Base(dir), rest)
	}
}

// root is one of Spec.Roots or Spec.Files: as given and resolved through
// symlinks. The backends work with canon (FSEvents reports real paths); the
// events and Skip get given.
type root struct {
	given, canon string
	// file: one of Spec.Files, only itself is watched.
	file bool
}

// holds is what follows r in the canonical path p, when p is r or, for a
// folder, inside it.
func (r root) holds(p string) (string, bool) {
	if r.file {
		return "", sameName(p, r.canon)
	}
	return under(p, r.canon)
}

// sameName reports whether two canonical paths name the same file. macOS
// reports a file as the disk spells it, and its usual volumes open it by
// another case or Unicode form too, so there both are compared folded: on a
// volume that tells them apart a neighbour may count as the file, which only
// reports a change that was not one.
func sameName(a, b string) bool {
	return a == b || runtime.GOOS == "darwin" && strings.EqualFold(norm.NFC.String(a), norm.NFC.String(b))
}

// Watch is one observation, created by Watcher.Watch.
type Watch struct {
	spec  Spec
	roots []root
	owner *Watcher

	events    chan Event
	ready     chan struct{}
	readyOnce sync.Once

	mu     sync.Mutex
	mode   Mode
	closed bool

	// data is the backend's state for this Watch (FSEvents' on macOS,
	// ReadDirectoryChangesW's on Windows).
	//lint:ignore U1000 only the darwin and windows backends use it
	data any
}

// Events delivers the changes. When the consumer falls behind, new events
// are dropped while others wait: one is enough to know that something
// changed. It is closed by Close.
func (wt *Watch) Events() <-chan Event { return wt.events }

// Ready is closed once the registration has finished, in any mode.
func (wt *Watch) Ready() <-chan struct{} { return wt.ready }

// Mode is how the Watch is observing (ModeStarting until Ready).
func (wt *Watch) Mode() Mode {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	return wt.mode
}

// Close stops the Watch and closes Events. Calling it again does nothing.
func (wt *Watch) Close() {
	wt.mu.Lock()
	if wt.closed {
		wt.mu.Unlock()
		return
	}
	wt.closed = true
	wt.mu.Unlock()

	w := wt.owner
	w.poll.remove(wt)
	if w.be != nil {
		w.be.unwatch(wt)
	}
	w.mu.Lock()
	delete(w.watches, wt)
	w.mu.Unlock()

	wt.mu.Lock()
	close(wt.events)
	wt.mu.Unlock()
	wt.markReady()
}

func (wt *Watch) isClosed() bool {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	return wt.closed
}

func (wt *Watch) setMode(m Mode) {
	wt.mu.Lock()
	wt.mode = m
	wt.mu.Unlock()
}

func (wt *Watch) markReady() { wt.readyOnce.Do(func() { close(wt.ready) }) }

// emit delivers ev without blocking: when the buffer is full the event is
// dropped (one is already waiting).
func (wt *Watch) emit(ev Event) {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	if wt.closed {
		return
	}
	select {
	case wt.events <- ev:
	default:
	}
}

// emitPath delivers a change of the canonical path p, unless Skip drops
// it. It reports whether p is under one of the roots.
func (wt *Watch) emitPath(p string) bool {
	given, ok := wt.given(p)
	if !ok {
		return false
	}
	if !wt.isRoot(given) && wt.skip(given) {
		return true
	}
	wt.emit(Event{Path: given})
	return true
}

// given turns a canonical path into its spelling under the given root.
func (wt *Watch) given(p string) (string, bool) {
	for _, r := range wt.roots {
		if rest, ok := r.holds(p); ok {
			return r.given + rest, true
		}
	}
	return "", false
}

// grows reports whether the canonical path p is in one of the folders
// watched whole, where a new folder is watched too.
func (wt *Watch) grows(p string) bool {
	for _, r := range wt.roots {
		if _, ok := r.holds(p); ok && !r.file {
			return true
		}
	}
	return false
}

func (wt *Watch) isRoot(given string) bool {
	for _, r := range wt.roots {
		if r.given == given {
			return true
		}
	}
	return false
}

// skipCanon is Skip for a canonical path; roots are never skipped.
func (wt *Watch) skipCanon(p string) bool {
	given, ok := wt.given(p)
	return ok && !wt.isRoot(given) && wt.skip(given)
}

func (wt *Watch) skip(given string) bool {
	return wt.spec.Skip != nil && wt.spec.Skip(given)
}

// under reports whether p is base or inside it, and returns what follows
// base ("" or "/…").
func under(p, base string) (string, bool) {
	if p == base {
		return "", true
	}
	if base == string(filepath.Separator) {
		return p, strings.HasPrefix(p, base)
	}
	if strings.HasPrefix(p, base) && p[len(base)] == filepath.Separator {
		return p[len(base):], true
	}
	return "", false
}

// isDir reports whether p is a folder, without following a final symlink.
func isDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}
