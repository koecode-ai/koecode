// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package platform

/*
#cgo LDFLAGS: -framework Network -framework SystemConfiguration -framework CoreFoundation
#include <SystemConfiguration/SystemConfiguration.h>
#include <Network/Network.h>
#include <dispatch/dispatch.h>
#include <stdint.h>

extern void koeNetworkPath(uintptr_t h, int status);
extern void koeNetworkCancelled(uintptr_t h);
extern void koeNetworkAddresses(uintptr_t h);

static void koe_store_changed(SCDynamicStoreRef store, CFArrayRef keys, void *info) {
	koeNetworkAddresses((uintptr_t)info);
}

// Follow renames and changes on interfaces outside the default path too.
static SCDynamicStoreRef koe_store_start(uintptr_t h, dispatch_queue_t q) {
	SCDynamicStoreContext ctx = {0, (void *)h, NULL, NULL, NULL};
	SCDynamicStoreRef store = SCDynamicStoreCreate(NULL, CFSTR("KoeCode network"), koe_store_changed, &ctx);
	if (!store) return NULL;
	CFStringRef names[] = {SCDynamicStoreKeyCreateHostNames(NULL), SCDynamicStoreKeyCreateComputerName(NULL)};
	CFStringRef interfaces[] = {CFSTR("State:/Network/Interface/[^/]+/(IPv4|IPv6|Link)")};
	CFArrayRef keys = CFArrayCreate(NULL, (const void **)names, 2, &kCFTypeArrayCallBacks);
	CFArrayRef patterns = CFArrayCreate(NULL, (const void **)interfaces, 1, &kCFTypeArrayCallBacks);
	Boolean ok = SCDynamicStoreSetNotificationKeys(store, keys, patterns) &&
		SCDynamicStoreSetDispatchQueue(store, q);
	CFRelease(names[0]);
	CFRelease(names[1]);
	CFRelease(keys);
	CFRelease(patterns);
	if (ok) return store;
	CFRelease(store);
	return NULL;
}

// koe_network_start starts a path monitor of every interface on a serial
// queue of its own: it hands each path's status to koeNetworkPath, the
// first one at once, and calls koeNetworkCancelled once it is cancelled,
// after every update.
static nw_path_monitor_t koe_network_start(uintptr_t h, SCDynamicStoreRef *store) {
	nw_path_monitor_t m = nw_path_monitor_create();
	if (m == NULL) return NULL;
	dispatch_queue_t q = dispatch_queue_create("ai.koecode.engine.network", DISPATCH_QUEUE_SERIAL);
	*store = koe_store_start(h, q);
	nw_path_monitor_set_queue(m, q);
	nw_path_monitor_set_update_handler(m, ^(nw_path_t path) {
		koeNetworkPath(h, (int)nw_path_get_status(path));
	});
	nw_path_monitor_set_cancel_handler(m, ^{
		koeNetworkCancelled(h);
		dispatch_release(q);
	});
	nw_path_monitor_start(m);
	return m;
}

static void koe_network_stop(nw_path_monitor_t m, SCDynamicStoreRef store) {
	// Unschedule before cancellation frees the handle on the same serial queue.
	if (store) {
		SCDynamicStoreSetDispatchQueue(store, NULL);
		CFRelease(store);
	}
	nw_path_monitor_cancel(m);
	nw_release(m);
}
*/
import "C"

import (
	"log/slog"
	"runtime/cgo"
	"time"
)

// networkWatched: this build watches the system's network.
const networkWatched = true

// darwinNetwork is what a path monitor's handlers reach: the report of
// each status and the end of the monitor.
type darwinNetwork struct {
	report     func(NetState, string)
	invalidate func()
	done       chan struct{}
}

//export koeNetworkAddresses
func koeNetworkAddresses(h C.uintptr_t) {
	cgo.Handle(h).Value().(*darwinNetwork).invalidate()
}

//export koeNetworkPath
func koeNetworkPath(h C.uintptr_t, status C.int) {
	w := cgo.Handle(h).Value().(*darwinNetwork)
	w.invalidate()
	w.report(NWPathState(int(status)), "nw_path_monitor")
}

//export koeNetworkCancelled
func koeNetworkCancelled(h C.uintptr_t) {
	w := cgo.Handle(h).Value().(*darwinNetwork)
	cgo.Handle(h).Delete()
	close(w.done)
}

// watchNetwork watches Network.framework's path monitor (nw_path_monitor,
// nw_path_get_status). Its stop cancels it and waits for its last handler.
func watchNetwork(report func(NetState, string), invalidate func(), log *slog.Logger) (stop func()) {
	w := &darwinNetwork{invalidate: invalidate, report: report, done: make(chan struct{})}
	h := cgo.NewHandle(w)
	var store C.SCDynamicStoreRef
	m := C.koe_network_start(C.uintptr_t(h), &store)
	if m == nil {
		h.Delete()
		log.Warn("network: no path monitor, the network stays unknown")
		return func() {}
	}
	if store == 0 {
		log.Warn("network: no SystemConfiguration notifications")
	}
	return func() {
		C.koe_network_stop(m, store)
		select {
		case <-w.done:
		case <-time.After(netStopWait):
			log.Warn("network: the path monitor did not end")
		}
	}
}
