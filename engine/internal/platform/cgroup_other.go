// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux

package platform

import "syscall"

// Only Linux has cgroups.
func detectCgroups() *Cgroups { return nil }

// setCgroup does nothing outside Linux.
func setCgroup(*syscall.SysProcAttr, int) {}

// cgroupsSupported reports whether this system can start children in a
// cgroup (setCgroup has an effect).
const cgroupsSupported = false
