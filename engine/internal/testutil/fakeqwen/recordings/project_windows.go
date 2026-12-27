// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import "strings"

// projectCase is dir as Qwen Code names a project from it: in lower case
// on Windows (its sanitizeCwd), whose paths ignore case.
func projectCase(dir string) string { return strings.ToLower(dir) }
