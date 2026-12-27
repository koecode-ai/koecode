// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package fswatch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// rdcw is the Windows backend: ReadDirectoryChangesW over each root,
// recursive, one directory handle per root and not one per folder, all on
// one I/O completion port for the whole Watcher, read by one goroutine.
//
// A root is also watched from the folder above it (non-recursively, its
// names only), the nearest that exists: that is how a root that is removed
// or moved away is seen to go, and to come back (a new clone at the same
// path), as FSEvents' WatchRoot does on macOS. A file root is watched from
// its folder only. An open folder cannot have the folders above it renamed
// on Windows: while a Watch lasts, its roots' parents cannot be renamed.
//
// A root inside another root of the same Watch (git's .git inside the
// repository) opens no handle of its own: the outer root's recursive
// handle already reads it, and one open inside the outer root would keep
// that from being renamed or moved, which its own handle allows.
type rdcw struct {
	w *Watcher

	mu   sync.Mutex
	port windows.Handle // the completion port; 0 until the first Watch
	perr error          // the port could not be made: every Watch polls
	done chan struct{}  // closed when the port's goroutine ends
	dirs map[uintptr]*dirHandle
	key  uintptr // the last completion key given
}

// dirHandle is one folder read with ReadDirectoryChangesW.
type dirHandle struct {
	h       windows.Handle
	key     uintptr
	path    string
	subtree bool
	filter  uint32
	r       *rootState
	ov      windows.Overlapped
	// buf receives FILE_NOTIFY_INFORMATION records, which must be aligned
	// on a DWORD: a slice of uint64 is.
	buf     []uint64
	pending bool // a read is under way: its completion will come
	closed  bool
}

// rootState is one root of a Watch.
type rootState struct {
	wt    *Watch
	canon string
	// file: one of Spec.Files, read only from the folder above it, even if
	// a folder takes its name.
	file bool
	// root reads the root folder and what it holds; nil while the root is
	// gone, and always for a file root.
	root *dirHandle
	// above reads the nearest folder above the root that exists, for the
	// name on the way to the root; nil for a drive's root.
	above *dirHandle
	// cover is the outermost other root of the Watch this one is inside,
	// whose handles read it; nil when it is watched by its own.
	cover *rootState
}

// watched reports whether the root's folder is read whole: by its own
// handle, or by its cover's.
func (rs *rootState) watched() bool {
	if rs.cover != nil {
		return rs.cover.watched()
	}
	return rs.root != nil
}

// covers gives each root inside another root of roots that outermost one as
// its cover. Of two equal roots, the first covers the second.
func covers(roots []*rootState) {
	for i, rs := range roots {
		for j, o := range roots {
			if i == j || (o.canon == rs.canon && j > i) {
				continue
			}
			if _, in := under(rs.canon, o.canon); in && (rs.cover == nil || len(o.canon) < len(rs.cover.canon)) {
				rs.cover = o
			}
		}
	}
}

type rdcwWatch struct{ roots []*rootState }

// The changes the root's handle reads: everything but the last access.
const rootFilter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_ATTRIBUTES | windows.FILE_NOTIFY_CHANGE_SIZE |
	windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_CREATION |
	windows.FILE_NOTIFY_CHANGE_SECURITY

// rdcwBuffer is the size of each read's buffer, 64 KiB: a burst larger
// than that between two reads is an overflow.
const rdcwBuffer = 64 << 10

// quitKey is the completion key that stops the port's goroutine.
const quitKey = 0

func newSystemBackend(w *Watcher) backend { return &rdcw{w: w, dirs: map[uintptr]*dirHandle{}} }

func (b *rdcw) watch(wt *Watch) {
	b.mu.Lock()
	if err := b.openPort(); err != nil {
		b.mu.Unlock()
		b.w.log.Warn("fswatch: cannot open the system file watcher; polling instead", "err", err)
		b.w.startPolling(wt)
		return
	}
	ws := &rdcwWatch{}
	for _, r := range wt.roots {
		ws.roots = append(ws.roots, &rootState{wt: wt, canon: r.canon, file: r.file})
	}
	covers(ws.roots)
	for _, rs := range ws.roots {
		if rs.cover == nil {
			b.settle(rs, true)
		}
	}
	// An essential root must be watched whole from the start.
	for i, rs := range ws.roots[:wt.spec.Essential] {
		if !rs.watched() && !isFile(rs.canon) {
			for _, rs := range ws.roots {
				b.release(rs)
			}
			b.mu.Unlock()
			b.w.log.Warn("fswatch: cannot watch an essential root; polling instead", "root", wt.roots[i].given)
			b.w.startPolling(wt)
			return
		}
	}
	wt.mu.Lock()
	wt.data = ws
	wt.mode = ModeNative
	wt.mu.Unlock()
	b.mu.Unlock()
	wt.markReady()
}

func (b *rdcw) unwatch(wt *Watch) {
	wt.mu.Lock()
	ws, _ := wt.data.(*rdcwWatch)
	wt.data = nil
	wt.mu.Unlock()
	if ws == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, rs := range ws.roots {
		b.release(rs)
	}
}

// close stops the port's goroutine once the reads that were cancelled
// have come back (they are queued before the quit), and closes the port.
func (b *rdcw) close() {
	b.mu.Lock()
	port, done := b.port, b.done
	b.mu.Unlock()
	if port == 0 {
		return
	}
	if err := windows.PostQueuedCompletionStatus(port, 0, quitKey, nil); err == nil {
		<-done
	}
	windows.CloseHandle(port)
}

// openPort makes the completion port and starts its goroutine, the first
// time; the caller holds b.mu.
func (b *rdcw) openPort() error {
	if b.port != 0 || b.perr != nil {
		return b.perr
	}
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		b.perr = err
		return err
	}
	b.port, b.done = port, make(chan struct{})
	go b.loop(port, b.done)
	return nil
}

// loop receives the completed reads until the quit key.
func (b *rdcw) loop(port windows.Handle, done chan struct{}) {
	defer close(done)
	for {
		var n uint32
		var key uintptr
		var ov *windows.Overlapped
		err := windows.GetQueuedCompletionStatus(port, &n, &key, &ov, windows.INFINITE)
		if ov == nil {
			// Only the quit comes without a read (or a port that broke).
			return
		}
		b.mu.Lock()
		if d := b.dirs[key]; d != nil {
			d.pending = false
			if d.closed {
				delete(b.dirs, key)
			} else {
				b.completed(d, n, err)
			}
		}
		b.mu.Unlock()
	}
}

// completed handles the read of d that ended with n bytes and err; the
// caller holds b.mu.
func (b *rdcw) completed(d *dirHandle, n uint32, err error) {
	rs := d.r
	// Too many changes for the buffer: they are lost.
	lost := errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) || (err == nil && n == 0)
	if d == rs.above {
		b.aboveChanged(d, n, err, lost)
		return
	}
	switch {
	case lost:
		rs.wt.emit(Event{Overflow: true})
	case err != nil:
		// The root went (removed: its next read is refused): the folder
		// above says when it is back.
		b.drop(d)
		rs.root = nil
		rs.wt.emitPath(rs.canon)
		return
	default:
		for _, c := range d.changes(n) {
			rs.wt.emitPath(filepath.Join(rs.canon, c.name))
		}
	}
	if err := d.read(); err != nil {
		b.drop(d)
		rs.root = nil
		rs.wt.emitPath(rs.canon)
	}
}

// aboveChanged handles the read of the folder above a root. A name on the
// way to the root that appeared, went or was renamed (or lost events, or a
// folder above that can no longer be read) sends the root to be looked at
// again: whether it is there and where the folder above it is. A change
// of the root itself is its own handle's to report, unless the root is a
// file (or is not there), which only this folder sees. The caller holds
// b.mu.
func (b *rdcw) aboveChanged(d *dirHandle, n uint32, err error, lost bool) {
	rs := d.r
	toRoot := nextName(d.path, rs.canon)
	again := err != nil || lost
	changed := false
	if !again {
		for _, c := range d.changes(n) {
			if !strings.EqualFold(c.name, toRoot) {
				continue
			}
			if c.action == windows.FILE_ACTION_MODIFIED {
				changed = changed || rs.root == nil
			} else {
				again = true
			}
		}
	}
	if err != nil && !lost {
		b.drop(d)
		rs.above = nil
	} else if err := d.read(); err != nil {
		b.drop(d)
		rs.above = nil
	}
	if again {
		b.settle(rs, true)
	}
	if again || changed {
		rs.wt.emitPath(rs.canon)
	}
}

// settle watches the nearest folder above the root that exists, and the
// root itself when it is a folder that exists: again (reopen) when it may
// be another folder now. The folder above is read before the root is
// looked at, so a root that comes back meanwhile is not missed. The caller
// holds b.mu.
func (b *rdcw) settle(rs *rootState, reopen bool) {
	above := existingAbove(rs.canon)
	if rs.above == nil || rs.above.path != above {
		if rs.above != nil {
			b.drop(rs.above)
			rs.above = nil
		}
		if above != "" {
			d, err := b.open(above, false, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME|
				windows.FILE_NOTIFY_CHANGE_SIZE|windows.FILE_NOTIFY_CHANGE_LAST_WRITE|windows.FILE_NOTIFY_CHANGE_ATTRIBUTES, rs)
			if err != nil {
				b.w.log.Warn("fswatch: cannot watch the folder above a root", "folder", above, "err", err)
			}
			rs.above = d
		}
	}
	if rs.root != nil && !reopen {
		return
	}
	if rs.root != nil {
		b.drop(rs.root)
		rs.root = nil
	}
	if rs.file || !isDir(rs.canon) {
		return
	}
	d, err := b.open(rs.canon, true, rootFilter, rs)
	if err != nil {
		b.w.log.Warn("fswatch: cannot watch a root", "root", rs.canon, "err", err)
		return
	}
	rs.root = d
}

// release stops watching a root; the caller holds b.mu.
func (b *rdcw) release(rs *rootState) {
	for _, d := range []*dirHandle{rs.root, rs.above} {
		if d != nil {
			b.drop(d)
		}
	}
	rs.root, rs.above = nil, nil
}

// open opens path for reading its changes, on the port, and starts the
// first read; the caller holds b.mu.
func (b *rdcw) open(path string, subtree bool, filter uint32, rs *rootState) (*dirHandle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Shared for deletion, so the folder can still be removed or renamed
	// while it is watched.
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	b.key++
	d := &dirHandle{h: h, key: b.key, path: path, subtree: subtree, filter: filter, r: rs, buf: make([]uint64, rdcwBuffer/8)}
	if _, err := windows.CreateIoCompletionPort(h, b.port, d.key, 0); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	if err := d.read(); err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	b.dirs[d.key] = d
	return d, nil
}

// drop closes d; the caller holds b.mu. A read under way is cancelled by
// the close and comes back through the port, which forgets d then: until
// then its buffer stays.
func (b *rdcw) drop(d *dirHandle) {
	if d.closed {
		return
	}
	d.closed = true
	windows.CloseHandle(d.h)
	if !d.pending {
		delete(b.dirs, d.key)
	}
}

// read starts the next read of d's changes.
func (d *dirHandle) read() error {
	d.ov = windows.Overlapped{}
	err := windows.ReadDirectoryChanges(d.h, (*byte)(unsafe.Pointer(&d.buf[0])), rdcwBuffer, d.subtree, d.filter, nil, &d.ov, 0)
	d.pending = err == nil
	return err
}

// change is one FILE_NOTIFY_INFORMATION record: what happened
// (FILE_ACTION_*) to name, a path relative to the folder read.
type change struct {
	action uint32
	name   string
}

// changes are the records of the n bytes d's last read returned.
func (d *dirHandle) changes(n uint32) []change {
	b := unsafe.Slice((*byte)(unsafe.Pointer(&d.buf[0])), n)
	var out []change
	for off := uint32(0); off+uint32(unsafe.Offsetof(windows.FileNotifyInformation{}.FileName)) <= n; {
		fi := (*windows.FileNotifyInformation)(unsafe.Pointer(&b[off]))
		out = append(out, change{action: fi.Action, name: windows.UTF16ToString(unsafe.Slice(&fi.FileName, fi.FileNameLength/2))})
		if fi.NextEntryOffset == 0 {
			break
		}
		off += fi.NextEntryOffset
	}
	return out
}

// existingAbove is the nearest folder above p that exists; "" for a
// drive's root.
func existingAbove(p string) string {
	for {
		up := filepath.Dir(p)
		if up == p {
			return ""
		}
		if isDir(up) {
			return up
		}
		p = up
	}
}

// nextName is the name, inside folder, on the way to p: p's first
// component below folder.
func nextName(folder, p string) string {
	rel, err := filepath.Rel(folder, p)
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return first
}

// isFile reports whether p is something other than a folder. Lstat, as
// isDir: canon is the root with its links resolved when the watch began
// (Watch), so a link there now was put there since, and is not followed:
// a root's handle watches the folder it opened, never another one a link
// names.
func isFile(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && !fi.IsDir()
}
