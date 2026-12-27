// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package platform

/*
#include <stdlib.h>
#include <unistd.h>
#include <mach/mach.h>
#include <libproc.h>

static int koe_resident(unsigned long long *out) {
	struct mach_task_basic_info info;
	mach_msg_type_number_t count = MACH_TASK_BASIC_INFO_COUNT;
	if (task_info(mach_task_self(), MACH_TASK_BASIC_INFO, (task_info_t)&info, &count) != KERN_SUCCESS) return -1;
	*out = info.resident_size;
	return 0;
}

// koe_open_fds returns the number of open descriptors, or -1.
static int koe_open_fds(void) {
	pid_t pid = getpid();
	int size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
	if (size <= 0) return -1;
	// Room for descriptors opened between the two calls.
	size += 64 * PROC_PIDLISTFD_SIZE;
	void *buf = malloc(size);
	if (buf == NULL) return -1;
	int n = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, buf, size);
	free(buf);
	if (n <= 0) return -1;
	return n / PROC_PIDLISTFD_SIZE;
}
*/
import "C"

// residentBytes asks the kernel for this task's resident size
// (MACH_TASK_BASIC_INFO), as ps and top do.
func residentBytes() (int64, bool) {
	var n C.ulonglong
	if C.koe_resident(&n) != 0 {
		return 0, false
	}
	return int64(n), true
}

// openFDs lists this process's descriptors with proc_pidinfo: reading
// /dev/fd fails on macOS when one of them cannot be stat'ed.
func openFDs() (int64, bool) {
	n := C.koe_open_fds()
	if n < 0 {
		return 0, false
	}
	return int64(n), true
}
