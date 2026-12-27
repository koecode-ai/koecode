// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The power source the Plan tab shows: on macOS from `pmset -g batt`, on
// Linux from /sys/class/power_supply, on Windows from GetSystemPowerStatus.
// A machine with no battery runs on mains power. The same sources tell
// whether the machine has a battery of its own at all: a laptop has one, a
// desktop has none.

// DefaultPowerCheckInterval is how often the power source is read again while
// someone shows a Plan tab.
const DefaultPowerCheckInterval = time.Minute

// ReadOnBattery tells whether this machine runs on battery now. Other
// systems, and a machine with no battery, run on mains power.
func ReadOnBattery() (bool, error) { return readOnBattery() }

// ReadHasBattery tells whether this machine has a battery of its own, a
// laptop's: not a peripheral's (a wireless mouse's or keyboard's) nor a
// UPS's. macOS lists its own battery apart from a UPS (PMSetHasBattery);
// Linux gives a peripheral's battery, a UPS's on USB among them, the scope
// Device, and a UPS of its own the type UPS (SysfsHasBattery); Windows
// marks a UPS's batteries as short-term (PowerCapabilitiesHaveBattery).
// The hardware does not change, so it is read once. Systems other than
// macOS, Linux and Windows do not say (errors.ErrUnsupported).
func ReadHasBattery() (bool, error) { return readHasBattery() }

// PowerCapabilitiesHaveBattery reads SYSTEM_POWER_CAPABILITIES: the
// machine has a battery of its own when system batteries are present and
// they are not short-term, as a UPS's are.
func PowerCapabilitiesHaveBattery(present, shortTerm bool) bool { return present && !shortTerm }

// ACLineOnBattery reads SYSTEM_POWER_STATUS's ACLineStatus: on battery
// when it is 0 (offline); 1 is mains power, and 255 (unknown) counts as
// mains power too.
func ACLineOnBattery(status byte) bool { return status == 0 }

// PMSetOnBattery reads `pmset -g batt`, whose first line is
// «Now drawing from 'Battery Power'» or «… 'AC Power'» (also on a Mac
// with no battery).
func PMSetOnBattery(out string) bool {
	first, _, _ := strings.Cut(out, "\n")
	return strings.Contains(first, "'Battery Power'")
}

// PMSetHasBattery reads `pmset -g batt`, which lists the Mac's own battery
// as « -InternalBattery-0 (id=…)…»; a Mac with none lists no source, or
// only a UPS under its own name.
func PMSetHasBattery(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "-InternalBattery-") {
			return true
		}
	}
	return false
}

// SysfsOnBattery reads the power supplies under root
// (/sys/class/power_supply): on battery when the machine's own battery
// discharges and no supply of type Mains or USB is online. No battery is
// mains power, and so is a root that does not exist (a container).
func SysfsOnBattery(root string) (bool, error) {
	mains, discharging := false, false
	err := eachPowerSupply(root, func(read func(name string) string) {
		switch read("type") {
		case "Mains", "USB":
			if read("online") == "1" {
				mains = true
			}
		case "Battery":
			if systemBattery(read) && read("status") == "Discharging" {
				discharging = true
			}
		}
	})
	return discharging && !mains, err
}

// SysfsHasBattery reads the power supplies under root
// (/sys/class/power_supply): whether one is the machine's own battery. A
// root that does not exist (a container) has none.
func SysfsHasBattery(root string) (bool, error) {
	has := false
	err := eachPowerSupply(root, func(read func(name string) string) {
		if read("type") == "Battery" && systemBattery(read) {
			has = true
		}
	})
	return has, err
}

// systemBattery tells whether a supply of type Battery is the machine's
// own: a peripheral's (a wireless mouse's or keyboard's, a game pad's, a
// UPS's on USB that the kernel's HID driver reports) has the scope Device;
// the machine's has System, or no scope in older kernels.
func systemBattery(read func(name string) string) bool {
	return read("scope") != "Device"
}

// eachPowerSupply calls f for every supply under root, with what reads one
// of its files (trimmed; "" when it has none). A root that does not exist
// lists none.
func eachPowerSupply(root string, f func(read func(name string) string)) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		f(func(name string) string {
			b, _ := os.ReadFile(filepath.Join(root, e.Name(), name))
			return strings.TrimSpace(string(b))
		})
	}
	return nil
}

// PowerSourceConfig configures a PowerSource.
type PowerSourceConfig struct {
	// Read reads the power source; nil is ReadOnBattery. Tests fake it.
	Read func() (bool, error)
	// Interval is how often Run reads it; DefaultPowerCheckInterval when
	// zero.
	Interval time.Duration
	// Watched tells whether anyone shows the power source; Run reads it
	// only then. Nil is always.
	Watched func() bool
	// OnChange is called, on Run's goroutine, when a read differs from the
	// last one.
	OnChange func()
}

// PowerSource is the power source as last read. It is safe for concurrent
// use.
type PowerSource struct {
	cfg PowerSourceConfig

	mu     sync.Mutex
	known  bool
	on     bool
	readAt time.Time
}

// NewPowerSource is a PowerSource not read yet.
func NewPowerSource(cfg PowerSourceConfig) *PowerSource {
	if cfg.Read == nil {
		cfg.Read = ReadOnBattery
	}
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultPowerCheckInterval
	}
	return &PowerSource{cfg: cfg}
}

// OnBattery tells whether the machine runs on battery, as last read; it
// reads it first when it was never read or not for an Interval (nobody
// watched it). A read that fails is mains power.
func (p *PowerSource) OnBattery() bool {
	p.mu.Lock()
	fresh := p.known && time.Since(p.readAt) < p.cfg.Interval
	on := p.on
	p.mu.Unlock()
	if fresh {
		return on
	}
	on, _ = p.Check()
	return on
}

// Check reads the power source now and tells whether it changed since the
// last read (the first read is no change).
func (p *PowerSource) Check() (on, changed bool) {
	on, err := p.cfg.Read()
	if err != nil {
		on = false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	changed = p.known && on != p.on
	p.known, p.on, p.readAt = true, on, time.Now()
	return on, changed
}

// Run reads the power source every Interval while it is watched and calls
// OnChange when it changed, until ctx ends.
func (p *PowerSource) Run(ctx context.Context) {
	t := time.NewTicker(p.cfg.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if p.cfg.Watched != nil && !p.cfg.Watched() {
			continue
		}
		if _, changed := p.Check(); changed && p.cfg.OnChange != nil {
			p.cfg.OnChange()
		}
	}
}
