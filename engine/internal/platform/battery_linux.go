// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// sysPowerSupply is where Linux lists its power supplies.
const sysPowerSupply = "/sys/class/power_supply"

// readOnBattery reads /sys/class/power_supply.
func readOnBattery() (bool, error) { return SysfsOnBattery(sysPowerSupply) }

// readHasBattery reads /sys/class/power_supply.
func readHasBattery() (bool, error) { return SysfsHasBattery(sysPowerSupply) }
