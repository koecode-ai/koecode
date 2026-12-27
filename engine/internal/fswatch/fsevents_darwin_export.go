// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package fswatch

/*
#include <stdint.h>
#include <CoreServices/CoreServices.h>
*/
import "C"

// koeFSEventsCallback is FSEvents' callback, called from a GCD thread. It
// lives apart from the C definitions because a file with //export can
// only declare C in its preamble.
//
//export koeFSEventsCallback
func koeFSEventsCallback(handle C.uintptr_t, n C.size_t, paths **C.char, flags *C.FSEventStreamEventFlags) {
	fseventsDeliver(handle, n, paths, flags)
}
