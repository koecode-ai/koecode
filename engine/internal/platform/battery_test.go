// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPMSetOnBattery(t *testing.T) {
	for out, want := range map[string]bool{
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1234)\t87%; discharging; 5:12 remaining present: true\n": true,
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=1234)\t100%; charged; 0:00 remaining present: true\n":         false,
		// A Mac with no battery.
		"Now drawing from 'AC Power'\n": false,
		"":                              false,
	} {
		if got := PMSetOnBattery(out); got != want {
			t.Errorf("PMSetOnBattery(%q) = %v, want %v", out, got, want)
		}
	}
}

func TestPMSetHasBattery(t *testing.T) {
	for out, want := range map[string]bool{
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1234)\t87%; discharging; 5:12 remaining present: true\n": true,
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=7864419)\t95%; charging; 0:36 remaining present: true\n":      true,
		// A Mac with no battery.
		"Now drawing from 'AC Power'\n": false,
		// A Mac with no battery of its own on a UPS.
		"Now drawing from 'UPS Power'\n -Back-UPS ES 700 (id=5678)\t100%; charged; 0:00 remaining present: true\n": false,
		"": false,
	} {
		if got := PMSetHasBattery(out); got != want {
			t.Errorf("PMSetHasBattery(%q) = %v, want %v", out, got, want)
		}
	}
}

// supplies writes a /sys/class/power_supply with the given files.
func supplies(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSysfsOnBattery(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"discharging, mains offline", map[string]string{
			"AC/type": "Mains", "AC/online": "0", "BAT0/type": "Battery", "BAT0/status": "Discharging",
		}, true},
		{"discharging, no mains listed", map[string]string{
			"BAT0/type": "Battery", "BAT0/status": "Discharging",
		}, true},
		{"charging", map[string]string{
			"AC/type": "Mains", "AC/online": "1", "BAT0/type": "Battery", "BAT0/status": "Charging",
		}, false},
		{"usb power", map[string]string{
			"usb/type": "USB", "usb/online": "1", "BAT0/type": "Battery", "BAT0/status": "Discharging",
		}, false},
		{"full", map[string]string{
			"AC/type": "Mains", "AC/online": "1", "BAT0/type": "Battery", "BAT0/status": "Full",
		}, false},
		{"no battery", map[string]string{"AC/type": "Mains", "AC/online": "1"}, false},
		// A desktop's wireless mouse discharges: the machine is on mains.
		{"peripheral discharging", map[string]string{
			"hidpp_battery_0/type": "Battery", "hidpp_battery_0/scope": "Device", "hidpp_battery_0/status": "Discharging",
		}, false},
		{"system scope", map[string]string{
			"BAT0/type": "Battery", "BAT0/scope": "System", "BAT0/status": "Discharging",
		}, true},
		{"nothing", map[string]string{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SysfsOnBattery(supplies(t, tc.files))
			if err != nil || got != tc.want {
				t.Fatalf("SysfsOnBattery = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
	// A system with no power_supply class (a container) is mains power.
	if got, err := SysfsOnBattery(filepath.Join(t.TempDir(), "missing")); err != nil || got {
		t.Fatalf("missing root = %v, %v", got, err)
	}
}

func TestSysfsHasBattery(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"laptop", map[string]string{
			"AC/type": "Mains", "AC/online": "1", "BAT0/type": "Battery", "BAT0/status": "Charging",
		}, true},
		{"laptop, system scope", map[string]string{"BAT1/type": "Battery", "BAT1/scope": "System"}, true},
		{"laptop with a wireless mouse", map[string]string{
			"BAT0/type": "Battery", "hidpp_battery_0/type": "Battery", "hidpp_battery_0/scope": "Device",
		}, true},
		{"desktop", map[string]string{"AC/type": "Mains", "AC/online": "1"}, false},
		// A desktop's wireless mouse and keyboard and its UPS are not its
		// battery.
		{"desktop with peripherals", map[string]string{
			"hidpp_battery_0/type": "Battery", "hidpp_battery_0/scope": "Device",
			"hid-keyboard-battery/type": "Battery", "hid-keyboard-battery/scope": "Device",
			"ups/type": "UPS",
		}, false},
		// A UPS on USB, which the kernel's HID driver reports as a
		// peripheral's battery.
		{"desktop with a UPS on USB", map[string]string{
			"AC/type": "Mains", "AC/online": "1",
			"hid-0003:051D:0002.0001-battery/type": "Battery", "hid-0003:051D:0002.0001-battery/scope": "Device",
		}, false},
		{"nothing", map[string]string{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SysfsHasBattery(supplies(t, tc.files))
			if err != nil || got != tc.want {
				t.Fatalf("SysfsHasBattery = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
	// A system with no power_supply class (a container) has none.
	if got, err := SysfsHasBattery(filepath.Join(t.TempDir(), "missing")); err != nil || got {
		t.Fatalf("missing root = %v, %v", got, err)
	}
}

func TestPowerCapabilitiesHaveBattery(t *testing.T) {
	for _, tc := range []struct {
		name               string
		present, shortTerm bool
		want               bool
	}{
		{"laptop", true, false, true},
		{"desktop", false, false, false},
		// A desktop on a UPS: its batteries are short-term.
		{"desktop with a UPS", true, true, false},
	} {
		if got := PowerCapabilitiesHaveBattery(tc.present, tc.shortTerm); got != tc.want {
			t.Errorf("%s: PowerCapabilitiesHaveBattery(%v, %v) = %v, want %v", tc.name, tc.present, tc.shortTerm, got, tc.want)
		}
	}
}

// The system's own reader answers on this machine (what it says depends
// on the machine).
func TestReadHasBattery(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		if _, err := ReadHasBattery(); !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("ReadHasBattery: %v, want ErrUnsupported", err)
		}
		return
	}
	if _, err := ReadHasBattery(); err != nil {
		t.Fatalf("ReadHasBattery: %v", err)
	}
}

// The system's own reader answers on this machine (what it says depends
// on the machine).
func TestReadOnBattery(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("mains power by definition")
	}
	if _, err := ReadOnBattery(); err != nil {
		t.Fatalf("ReadOnBattery: %v", err)
	}
}

func TestACLineOnBattery(t *testing.T) {
	for status, want := range map[byte]bool{0: true, 1: false, 255: false} {
		if got := ACLineOnBattery(status); got != want {
			t.Errorf("ACLineOnBattery(%d) = %v, want %v", status, got, want)
		}
	}
}

// fakeBattery is a battery reader the test switches.
type fakeBattery struct {
	mu    sync.Mutex
	on    bool
	err   error
	reads int
}

func (f *fakeBattery) read() (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.on, f.err
}

func (f *fakeBattery) set(on bool, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on, f.err = on, err
}

func (f *fakeBattery) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

// TestPowerSource: read every interval while watched, OnChange only when it
// changed, nothing read while nobody watches, and a failed read is mains
// power.
func TestPowerSource(t *testing.T) {
	fake := &fakeBattery{}
	var watched atomic.Bool
	changes := make(chan bool, 16)
	var p *PowerSource
	p = NewPowerSource(PowerSourceConfig{
		Read:     fake.read,
		Interval: 20 * time.Millisecond,
		Watched:  watched.Load,
		OnChange: func() { changes <- p.OnBattery() },
	})
	if p.OnBattery() {
		t.Fatal("first read: on battery")
	}
	if fake.count() != 1 {
		t.Fatalf("reads %d, want 1", fake.count())
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	// Nobody watches: nothing read, nothing sent.
	fake.set(true, nil)
	time.Sleep(100 * time.Millisecond)
	if n := fake.count(); n != 1 {
		t.Fatalf("read %d times while unwatched", n)
	}

	watched.Store(true)
	select {
	case on := <-changes:
		if !on {
			t.Fatal("change to battery reported as mains")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no change sent")
	}
	// Unchanged reads send nothing.
	before := fake.count()
	time.Sleep(100 * time.Millisecond)
	if fake.count() <= before {
		t.Fatal("not read again while watched")
	}
	select {
	case <-changes:
		t.Fatal("change sent with nothing changed")
	default:
	}
	// A failed read is mains power: a change back.
	fake.set(true, errors.New("pmset failed"))
	select {
	case on := <-changes:
		if on {
			t.Fatal("failed read reported as battery")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no change sent")
	}
}

// A value not read for an interval (nobody watched) is read again.
func TestPowerSourceStale(t *testing.T) {
	fake := &fakeBattery{}
	p := NewPowerSource(PowerSourceConfig{Read: fake.read, Interval: 30 * time.Millisecond})
	p.OnBattery()
	p.OnBattery()
	if fake.count() != 1 {
		t.Fatalf("reads %d, want 1 within the interval", fake.count())
	}
	fake.set(true, nil)
	time.Sleep(50 * time.Millisecond)
	if !p.OnBattery() || fake.count() != 2 {
		t.Fatalf("stale value not read again (reads %d)", fake.count())
	}
}
