// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// procGetPwrCapabilities is powrprof's GetPwrCapabilities, which
// golang.org/x/sys/windows does not declare.
var procGetPwrCapabilities = windows.NewLazySystemDLL("powrprof.dll").NewProc("GetPwrCapabilities")

// systemPowerStatus is SYSTEM_POWER_STATUS.
type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// readOnBattery asks GetSystemPowerStatus.
func readOnBattery() (bool, error) {
	s, err := powerStatus()
	if err != nil {
		return false, err
	}
	return ACLineOnBattery(s.ACLineStatus), nil
}

// systemPowerCapabilities is SYSTEM_POWER_CAPABILITIES (76 bytes): its
// BOOLEANs up to SystemBatteriesPresent and BatteriesAreShortTerm at
// offsets 30 and 31, then the three BATTERY_REPORTING_SCALEs and five
// SYSTEM_POWER_STATEs, which nothing here reads.
type systemPowerCapabilities struct {
	_                      [30]byte
	SystemBatteriesPresent byte
	BatteriesAreShortTerm  byte
	_                      [44]byte
}

// readHasBattery asks GetPwrCapabilities. GetSystemPowerStatus would not
// do: it counts a UPS on USB as the system's battery.
func readHasBattery() (bool, error) {
	var c systemPowerCapabilities
	if r, _, err := procGetPwrCapabilities.Call(uintptr(unsafe.Pointer(&c))); r == 0 {
		return false, err
	}
	return PowerCapabilitiesHaveBattery(c.SystemBatteriesPresent != 0, c.BatteriesAreShortTerm != 0), nil
}

// powerStatus is GetSystemPowerStatus's answer.
func powerStatus() (systemPowerStatus, error) {
	var s systemPowerStatus
	if r, _, err := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return s, err
	}
	return s, nil
}
