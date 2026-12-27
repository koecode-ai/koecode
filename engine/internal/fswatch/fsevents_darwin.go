// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package fswatch

/*
#cgo LDFLAGS: -framework CoreServices -framework CoreFoundation
#include <stdint.h>
#include <stdlib.h>
#include <dispatch/dispatch.h>
#include <CoreServices/CoreServices.h>

// Defined by //export in fsevents_darwin_export.go.
extern void koeFSEventsCallback(uintptr_t handle, size_t n, char **paths, FSEventStreamEventFlags *flags);

static void koe_fsevents_cb(ConstFSEventStreamRef stream, void *info, size_t n, void *paths,
		const FSEventStreamEventFlags flags[], const FSEventStreamEventId ids[]) {
	koeFSEventsCallback((uintptr_t)info, n, (char **)paths, (FSEventStreamEventFlags *)flags);
}

// koe_fsevents_start creates and starts one stream over paths on its own
// serial queue. NULL when FSEvents refuses it.
static FSEventStreamRef koe_fsevents_start(uintptr_t handle, char **paths, int n, double latency,
		dispatch_queue_t *queue) {
	CFMutableArrayRef list = CFArrayCreateMutable(NULL, n, &kCFTypeArrayCallBacks);
	if (list == NULL) return NULL;
	for (int i = 0; i < n; i++) {
		CFStringRef s = CFStringCreateWithCString(NULL, paths[i], kCFStringEncodingUTF8);
		if (s == NULL) continue;
		CFArrayAppendValue(list, s);
		CFRelease(s);
	}
	FSEventStreamContext ctx = {0, (void *)handle, NULL, NULL, NULL};
	FSEventStreamRef stream = FSEventStreamCreate(NULL, koe_fsevents_cb, &ctx, list,
		kFSEventStreamEventIdSinceNow, latency,
		kFSEventStreamCreateFlagFileEvents | kFSEventStreamCreateFlagNoDefer | kFSEventStreamCreateFlagWatchRoot);
	CFRelease(list);
	if (stream == NULL) return NULL;
	dispatch_queue_t q = dispatch_queue_create("ai.koecode.fswatch", DISPATCH_QUEUE_SERIAL);
	FSEventStreamSetDispatchQueue(stream, q);
	if (!FSEventStreamStart(stream)) {
		FSEventStreamInvalidate(stream);
		FSEventStreamRelease(stream);
		dispatch_release(q);
		return NULL;
	}
	*queue = q;
	return stream;
}

static void koe_noop(void *ctx) {}

// koe_fsevents_stop stops the stream and waits until no callback runs on
// its queue: after it returns the handle can go.
static void koe_fsevents_stop(FSEventStreamRef stream, dispatch_queue_t q) {
	FSEventStreamStop(stream);
	FSEventStreamInvalidate(stream);
	dispatch_sync_f(q, NULL, koe_noop);
	FSEventStreamRelease(stream);
	dispatch_release(q);
}

// koe_fsevents_lost is the flags that mean events were lost or must be
// rescanned.
static const FSEventStreamEventFlags koe_fsevents_lost =
	kFSEventStreamEventFlagMustScanSubDirs | kFSEventStreamEventFlagUserDropped | kFSEventStreamEventFlagKernelDropped;
*/
import "C"

import (
	"path/filepath"
	"runtime/cgo"
	"unsafe"
)

// fseventsLatency is how long FSEvents gathers events before calling back
// (NoDefer delivers the first one at once).
const fseventsLatency = 0.1

// fsevents is the macOS backend: one FSEvents stream per Watch over all
// its roots. It is recursive and opens no descriptor per folder (kqueue
// would need one per file and folder, and does not see a file changing
// inside a folder). Skipped folders still send their events: they are
// dropped in Go with one prefix comparison per path.
type fsevents struct {
	w *Watcher
}

// fseventsWatch is a Watch's stream.
type fseventsWatch struct {
	stream C.FSEventStreamRef
	queue  C.dispatch_queue_t
	handle cgo.Handle
}

func newSystemBackend(w *Watcher) backend { return fsevents{w: w} }

func (b fsevents) watch(wt *Watch) {
	paths := make([]*C.char, len(wt.roots))
	for i, r := range wt.roots {
		// A stream watches folders only (FSEventStreamCreate): a file is
		// watched from its own, and emitPath drops the rest.
		if r.file {
			paths[i] = C.CString(filepath.Dir(r.canon))
		} else {
			paths[i] = C.CString(r.canon)
		}
	}
	defer func() {
		for _, p := range paths {
			C.free(unsafe.Pointer(p))
		}
	}()
	h := cgo.NewHandle(wt)
	var q C.dispatch_queue_t
	stream := C.koe_fsevents_start(C.uintptr_t(h), (**C.char)(unsafe.Pointer(&paths[0])), C.int(len(paths)), C.double(fseventsLatency), &q)
	if stream == nil {
		h.Delete()
		b.w.log.Warn("fswatch: cannot start an FSEvents stream; polling instead", "root", wt.roots[0].given)
		b.w.startPolling(wt)
		return
	}
	wt.mu.Lock()
	wt.data = &fseventsWatch{stream: stream, queue: q, handle: h}
	wt.mode = ModeNative
	wt.mu.Unlock()
	wt.markReady()
}

// unwatch stops the stream, waits for its queue and only then deletes the
// handle, so no callback finds it gone.
func (b fsevents) unwatch(wt *Watch) {
	wt.mu.Lock()
	fw, _ := wt.data.(*fseventsWatch)
	wt.data = nil
	wt.mu.Unlock()
	if fw == nil {
		return
	}
	C.koe_fsevents_stop(fw.stream, fw.queue)
	fw.handle.Delete()
}

func (fsevents) close() {}

// lostUnder reports whether what must be rescanned (p and all it holds)
// reaches wt: always with a folder watched whole; with files only, when one
// is in it.
func (wt *Watch) lostUnder(p string) bool {
	for _, r := range wt.roots {
		if !r.file {
			return true
		}
		if _, ok := under(r.canon, p); ok {
			return true
		}
	}
	return false
}

// folderChanged reports the files whose folder is dir: it, or one above it,
// was removed, moved or put back, and its files send nothing of their own.
func (wt *Watch) folderChanged(dir string) {
	for _, r := range wt.roots {
		if r.file && filepath.Dir(r.canon) == dir {
			wt.emit(Event{Path: r.given})
		}
	}
}

// fseventsDeliver runs on the stream's queue.
func fseventsDeliver(handle C.uintptr_t, n C.size_t, paths **C.char, flags *C.FSEventStreamEventFlags) {
	wt := cgo.Handle(handle).Value().(*Watch)
	ps := unsafe.Slice(paths, int(n))
	fs := unsafe.Slice(flags, int(n))
	for i := range ps {
		p := filepath.Clean(C.GoString(ps[i]))
		if fs[i]&C.koe_fsevents_lost != 0 {
			if wt.lostUnder(p) {
				wt.emit(Event{Overflow: true})
			}
			continue
		}
		if fs[i]&C.kFSEventStreamEventFlagRootChanged != 0 {
			wt.folderChanged(p)
		}
		wt.emitPath(p)
	}
}
