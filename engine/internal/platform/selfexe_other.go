// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix && !linux

package platform

import "os"

// selfExe is the binary a held start re-executes as its trampoline: the
// file the running one was started from (macOS has no /proc/self/exe; an
// update in place leaves a newer engine there, which speaks the same hold
// protocol, heldEnv).
func selfExe() (string, error) { return os.Executable() }
