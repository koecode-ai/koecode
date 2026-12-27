// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import "os"

// Elevated reports whether this process runs as root.
func Elevated() bool { return os.Geteuid() == 0 }
