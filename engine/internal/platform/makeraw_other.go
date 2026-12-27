// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && !windows

package platform

// MakeRaw is only implemented on macOS, Linux and Windows.
func MakeRaw(int) (func() error, error) { return nil, errNoTTY }

func CopyKey(int, int) (func() bool, func() error) { return nil, nil }
