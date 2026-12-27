// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// selfExe is the binary a held start re-executes as its trampoline: the
// running one, even when an update replaced or removed its file.
func selfExe() (string, error) { return "/proc/self/exe", nil }
