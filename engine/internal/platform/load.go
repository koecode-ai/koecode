// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "sync"

// MachineLoad is how busy the machine is, as the plans' load guard reads
// it: the load average per logical core, the share of CPU time spent
// working, and the TCP sockets in use against the ephemeral port range.
// A signal that could not be read has its ok false and stops nothing.
type MachineLoad struct {
	// LoadPerCore is the 1-minute load average over the logical cores.
	LoadPerCore float64
	LoadOK      bool
	// CPUBusy is the share of all cores' time spent running something
	// (0 to 1) since the reader's previous reading. Time idle or waiting
	// for I/O is not busy, so threads blocked in the kernel, which the
	// load average counts on macOS, do not raise it.
	CPUBusy float64
	CPUOK   bool
	// PortsUsed are the TCP sockets in use (TIME_WAIT included), and
	// PortsTotal the ports of the ephemeral range.
	PortsUsed, PortsTotal int
	PortsOK               bool
}

// PortsShare is PortsUsed over PortsTotal, 0 when not read.
func (m MachineLoad) PortsShare() float64 {
	if !m.PortsOK || m.PortsTotal <= 0 {
		return 0
	}
	return float64(m.PortsUsed) / float64(m.PortsTotal)
}

// cpuTimes is the time all cores have spent since boot, in the system's
// own unit: running something (busy) and in all (total).
type cpuTimes struct{ busy, total uint64 }

// busySince is the share of the time between since and t spent busy;
// false when no time passed or a counter went back.
func (t cpuTimes) busySince(since cpuTimes) (float64, bool) {
	if t.total <= since.total || t.busy < since.busy || t.busy-since.busy > t.total-since.total {
		return 0, false
	}
	return float64(t.busy-since.busy) / float64(t.total-since.total), true
}

// LoadReader reads the machine's load. The CPU's share busy is a
// difference of the system's counters, so the reader keeps the previous
// ones: each reading's share is that since the one before, and the first
// one's since the reader was made. It is safe for concurrent use.
type LoadReader struct {
	mu       sync.Mutex
	last     cpuTimes
	lastOK   bool
	cpu      func() (cpuTimes, bool)
	loadPort func() MachineLoad
}

// NewLoadReader makes a reader of this machine's load, taking the CPU's
// counters it starts from.
func NewLoadReader() *LoadReader {
	return newLoadReader(readCPUTimes, readLoadAndPorts)
}

func newLoadReader(cpu func() (cpuTimes, bool), loadPort func() MachineLoad) *LoadReader {
	r := &LoadReader{cpu: cpu, loadPort: loadPort}
	r.last, r.lastOK = cpu()
	return r
}

// Read reads the machine's load now.
func (r *LoadReader) Read() MachineLoad {
	m := r.loadPort()
	r.mu.Lock()
	defer r.mu.Unlock()
	now, ok := r.cpu()
	if ok && r.lastOK {
		m.CPUBusy, m.CPUOK = now.busySince(r.last)
	}
	r.last, r.lastOK = now, ok
	return m
}
