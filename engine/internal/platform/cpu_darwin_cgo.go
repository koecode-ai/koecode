// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package platform

/*
#include <mach/mach.h>

// koe_cpu_ticks fills the ticks all cores spent in each state since boot
// (HOST_CPU_LOAD_INFO), or returns -1.
static int koe_cpu_ticks(unsigned long long out[CPU_STATE_MAX]) {
	host_cpu_load_info_data_t info;
	mach_msg_type_number_t count = HOST_CPU_LOAD_INFO_COUNT;
	mach_port_t host = mach_host_self();
	kern_return_t kr = host_statistics(host, HOST_CPU_LOAD_INFO, (host_info_t)&info, &count);
	mach_port_deallocate(mach_task_self(), host);
	if (kr != KERN_SUCCESS) return -1;
	for (int i = 0; i < CPU_STATE_MAX; i++) out[i] = info.cpu_ticks[i];
	return 0;
}
*/
import "C"

// readCPUTimes asks the kernel for the ticks all cores spent in each state
// (host_statistics, HOST_CPU_LOAD_INFO): user, system and nice are busy,
// idle is not. A thread blocked on I/O leaves its core idle.
func readCPUTimes() (cpuTimes, bool) {
	var t [C.CPU_STATE_MAX]C.ulonglong
	if C.koe_cpu_ticks(&t[0]) != 0 {
		return cpuTimes{}, false
	}
	busy := uint64(t[C.CPU_STATE_USER]) + uint64(t[C.CPU_STATE_SYSTEM]) + uint64(t[C.CPU_STATE_NICE])
	return cpuTimes{busy: busy, total: busy + uint64(t[C.CPU_STATE_IDLE])}, true
}
