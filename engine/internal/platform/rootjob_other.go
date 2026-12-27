// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

// rootsByJob: RootOf walks the parents on Unix, where no Job Object tells
// whose a process is.
const rootsByJob = false

func rootByJob(int, []ProcRoot) (ProcRoot, bool) { return ProcRoot{}, false }
