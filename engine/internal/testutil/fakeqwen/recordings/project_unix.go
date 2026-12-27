// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package recordings

// projectCase is dir as Qwen Code names a project from it: as it is.
func projectCase(dir string) string { return dir }
