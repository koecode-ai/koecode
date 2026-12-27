// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package gitexec

// LongPaths says git keeps to MAX_PATH (260) here unless core.longpaths is
// on, which a plan's worktree inside a deep project needs: Windows.
const LongPaths = true

// platformArgs come before every git's own arguments: core.longpaths on
// (LongPaths).
var platformArgs = []string{"-c", "core.longpaths=true"}
