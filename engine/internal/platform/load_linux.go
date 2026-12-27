// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"runtime"
)

func readProcFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// readLoadAndPorts reads /proc/loadavg over the logical cores, and the TCP
// sockets in use and in TIME_WAIT (/proc/net/sockstat and sockstat6)
// against /proc/sys/net/ipv4/ip_local_port_range.
func readLoadAndPorts() MachineLoad {
	// The load average is the whole system's: its cores are all those
	// online, not only this process's affinity (runtime.NumCPU).
	cores := onlineCPUs(readProcFile("/sys/devices/system/cpu/online"))
	if cores <= 0 {
		cores = runtime.NumCPU()
	}
	return parseLinuxLoad(readProcFile("/proc/loadavg"), readProcFile("/proc/net/sockstat"),
		readProcFile("/proc/net/sockstat6"), readProcFile("/proc/sys/net/ipv4/ip_local_port_range"), cores)
}

// readCPUTimes reads the time all cores spent in each state from the
// «cpu» line of /proc/stat (proc(5)).
func readCPUTimes() (cpuTimes, bool) {
	return parseLinuxCPU(readProcFile("/proc/stat"))
}
