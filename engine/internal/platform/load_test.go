// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"math"
	"runtime"
	"testing"
	"time"
)

func TestParseLinuxLoad(t *testing.T) {
	m := parseLinuxLoad("24.00 10.5 3.2 4/900 1234\n",
		"sockets: used 900\nTCP: inuse 100 orphan 2 tw 9000 alloc 120 mem 30\nUDP: inuse 5 mem 1\n",
		"TCP6: inuse 50\nUDP6: inuse 2\n",
		"32768\t60999\n", 12)
	if !m.LoadOK || math.Abs(m.LoadPerCore-2.0) > 1e-9 {
		t.Fatalf("load %+v", m)
	}
	if !m.PortsOK || m.PortsUsed != 9150 || m.PortsTotal != 28232 {
		t.Fatalf("ports %+v", m)
	}
	if none := parseLinuxLoad("", "", "", "", 4); none.LoadOK || none.PortsOK || none.PortsShare() != 0 {
		t.Fatalf("nothing read: %+v", none)
	}
}

func TestOnlineCPUs(t *testing.T) {
	for list, want := range map[string]int{"0-11\n": 12, "0": 1, "0-3,8-11": 8, "": 0, "x": 0, "3-1": 0} {
		if got := onlineCPUs(list); got != want {
			t.Errorf("onlineCPUs(%q) = %d, want %d", list, got, want)
		}
	}
}

func TestParseLinuxCPU(t *testing.T) {
	// user nice system idle iowait irq softirq steal guest guest_nice
	got, ok := parseLinuxCPU("cpu  100 5 40 800 300 3 2 0 7 0\ncpu0 1 2 3 4 5 6 7 8 9 10\n")
	if !ok || got != (cpuTimes{busy: 150, total: 1250}) {
		t.Fatalf("got %+v %v", got, ok)
	}
	if got, ok := parseLinuxCPU("cpu 10 0 5 85\n"); !ok || got != (cpuTimes{busy: 15, total: 100}) {
		t.Fatalf("four columns: %+v %v", got, ok)
	}
	for _, bad := range []string{"", "intr 1 2 3\n", "cpu 1 x 3 4\n", "cpu 1 2\n"} {
		if _, ok := parseLinuxCPU(bad); ok {
			t.Errorf("parseLinuxCPU(%q) read", bad)
		}
	}
}

// The busy share is that since the previous reading, not since boot;
// threads waiting for I/O (time counted idle) do not make it busy, and a
// counter that goes back or does not move gives no share.
func TestLoadReaderBusyShare(t *testing.T) {
	times := []cpuTimes{{busy: 9000, total: 10000}}
	ok := true
	cpu := func() (cpuTimes, bool) { return times[len(times)-1], ok }
	r := newLoadReader(cpu, func() MachineLoad { return MachineLoad{LoadPerCore: 15, LoadOK: true} })
	step := func(busy, total uint64) MachineLoad {
		times = append(times, cpuTimes{busy: busy, total: total})
		return r.Read()
	}
	if m := step(9470, 11000); !m.CPUOK || math.Abs(m.CPUBusy-0.47) > 1e-9 || !m.LoadOK || m.LoadPerCore != 15 {
		t.Fatalf("reading %+v", m)
	}
	if m := step(10450, 12000); !m.CPUOK || math.Abs(m.CPUBusy-0.98) > 1e-9 {
		t.Fatalf("saturated %+v", m)
	}
	if m := step(10450, 12000); m.CPUOK {
		t.Fatalf("no time passed: %+v", m)
	}
	if m := step(5, 10); m.CPUOK {
		t.Fatalf("a counter went back: %+v", m)
	}
	if m := step(10, 20); !m.CPUOK || m.CPUBusy != 0.5 {
		t.Fatalf("after the counters went back: %+v", m)
	}
	ok = false
	if m := step(20, 40); m.CPUOK {
		t.Fatalf("unread %+v", m)
	}
	ok = true
	if m := step(30, 60); m.CPUOK {
		t.Fatalf("no previous counters: %+v", m)
	}
}

// On the machines the engine runs on, the reading works.
func TestReadMachineLoad(t *testing.T) {
	r := NewLoadReader()
	var m MachineLoad
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
		if m = r.Read(); m.CPUOK {
			break
		}
	}
	cpu := runtime.GOOS == "linux" || runtime.GOOS == "windows" || runtime.GOOS == "darwin" && cgoEnabled
	if m.CPUOK != cpu || m.CPUOK && (m.CPUBusy < 0 || m.CPUBusy > 1) {
		t.Fatalf("CPU reading on %s: %+v", runtime.GOOS, m)
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if m.LoadOK || m.PortsOK {
			t.Fatalf("read on %s: %+v", runtime.GOOS, m)
		}
		return
	}
	if !m.LoadOK || m.LoadPerCore < 0 || !m.PortsOK || m.PortsTotal <= 0 || m.PortsUsed < 0 {
		t.Fatalf("reading %+v", m)
	}
}
