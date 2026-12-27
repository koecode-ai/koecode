// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"encoding/binary"

	"golang.org/x/sys/unix"
)

// readLoadAndPorts reads the load average (vm.loadavg over hw.logicalcpu)
// and the TCP sockets (net.inet.tcp.pcbcount, which counts TIME_WAIT)
// against net.inet.ip.portrange.first..last.
func readLoadAndPorts() MachineLoad {
	var m MachineLoad
	if raw, err := unix.SysctlRaw("vm.loadavg"); err == nil && len(raw) >= 24 {
		// struct loadavg { fixpt_t ldavg[3]; long fscale; }: three uint32,
		// padding, an int64.
		ld := binary.LittleEndian.Uint32(raw[0:4])
		scale := binary.LittleEndian.Uint64(raw[16:24])
		if cores, err := unix.SysctlUint32("hw.logicalcpu"); err == nil && cores > 0 && scale > 0 {
			m.LoadPerCore = float64(ld) / float64(scale) / float64(cores)
			m.LoadOK = true
		}
	}
	used, err1 := unix.SysctlUint32("net.inet.tcp.pcbcount")
	first, err2 := unix.SysctlUint32("net.inet.ip.portrange.first")
	last, err3 := unix.SysctlUint32("net.inet.ip.portrange.last")
	if err1 == nil && err2 == nil && err3 == nil && last > first {
		m.PortsUsed, m.PortsTotal, m.PortsOK = int(used), int(last-first+1), true
	}
	return m
}
