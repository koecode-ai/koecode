// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && !windows

package platform

// ProcessInfo is only implemented on macOS, Linux and Windows.
func ProcessInfo(pid int) (ProcInfo, error) {
	return ProcInfo{}, ErrNoProcess
}

// ProcessCommand is only implemented on macOS, Linux and Windows.
func ProcessCommand(pid int) (string, []string, error) { return "", nil, ErrNoProcess }
