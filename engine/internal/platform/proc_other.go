// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux

package platform

import "syscall"

func setDeathSignal(*syscall.SysProcAttr) {}

// SessionMembers is only implemented on macOS and Linux.
func SessionMembers(sid int) []int { return nil }

// parents is only implemented on macOS and Linux.
func parents() map[int]int { return nil }
