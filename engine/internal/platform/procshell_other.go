// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && !windows

package platform

// defaultShells is tried when $SHELL is not set.
var defaultShells = []string{"/bin/sh"}
