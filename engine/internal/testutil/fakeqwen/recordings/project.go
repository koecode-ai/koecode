// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import "regexp"

// ProjectName is the name Qwen Code gives the folder of project dir under
// ~/.qwen/projects (Project in a recording): its path, as the system
// names it (projectCase), with every character but ASCII letters and
// digits a dash.
func ProjectName(dir string) string {
	return nonAlnum.ReplaceAllString(projectCase(dir), "-")
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)
