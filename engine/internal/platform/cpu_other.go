// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !windows && !(darwin && cgo)

package platform

// readCPUTimes reads nothing on this system: the CPU stops no agent.
func readCPUTimes() (cpuTimes, bool) { return cpuTimes{}, false }
