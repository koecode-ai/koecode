// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"strconv"
	"strings"
)

// onlineCPUs counts the CPUs of a cpu list such as «0-3,8-11»; 0 when it
// cannot be read.
func onlineCPUs(list string) int {
	n := 0
	for _, part := range strings.Split(strings.TrimSpace(list), ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			return 0
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil || b < a {
				return 0
			}
		}
		n += b - a + 1
	}
	return n
}

// parseLinuxLoad is readLoadAndPorts' reading on Linux from the files'
// contents ("" for one that could not be read).
func parseLinuxLoad(loadavg, sockstat, sockstat6, portRange string, cores int) MachineLoad {
	var m MachineLoad
	if f := strings.Fields(loadavg); len(f) > 0 && cores > 0 {
		if v, err := strconv.ParseFloat(f[0], 64); err == nil {
			m.LoadPerCore, m.LoadOK = v/float64(cores), true
		}
	}
	used, found := 0, false
	for _, line := range strings.Split(sockstat+"\n"+sockstat6, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || (f[0] != "TCP:" && f[0] != "TCP6:") {
			continue
		}
		for i := 1; i+1 < len(f); i += 2 {
			if f[i] == "inuse" || f[i] == "tw" {
				if n, err := strconv.Atoi(f[i+1]); err == nil {
					used += n
					found = true
				}
			}
		}
	}
	if r := strings.Fields(portRange); found && len(r) == 2 {
		first, err1 := strconv.Atoi(r[0])
		last, err2 := strconv.Atoi(r[1])
		if err1 == nil && err2 == nil && last > first {
			m.PortsUsed, m.PortsTotal, m.PortsOK = used, last-first+1, true
		}
	}
	return m
}

// parseLinuxCPU reads the «cpu» line of /proc/stat: user, nice, system,
// idle, iowait, irq, softirq and steal, in USER_HZ. Idle and iowait are
// not busy: a core whose threads wait for I/O is free to run another.
// Guest time is already in user and nice.
func parseLinuxCPU(stat string) (cpuTimes, bool) {
	line, _, _ := strings.Cut(stat, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return cpuTimes{}, false
	}
	var v [8]uint64
	for i := range v {
		if i+1 >= len(f) {
			break // older kernels have fewer columns
		}
		n, err := strconv.ParseUint(f[i+1], 10, 64)
		if err != nil {
			return cpuTimes{}, false
		}
		v[i] = n
	}
	idle := v[3] + v[4]
	busy := v[0] + v[1] + v[2] + v[5] + v[6] + v[7]
	return cpuTimes{busy: busy, total: busy + idle}, true
}
