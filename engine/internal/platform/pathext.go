// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"path/filepath"
	"strings"
)

// defaultPathExt is Windows' PATHEXT when the environment has none.
const defaultPathExt = ".COM;.EXE;.BAT;.CMD"

// HasExecutableExt reports whether name ends in one of the extensions of
// pathExt, a PATHEXT value («.COM;.EXE;…», defaultPathExt when empty),
// ignoring case: what makes a file one Windows runs by its name. It is
// plain text work, so it is tested on every system.
func HasExecutableExt(name, pathExt string) bool {
	ext := filepath.Ext(name)
	if ext == "" {
		return false
	}
	for _, e := range PathExts(pathExt) {
		if strings.EqualFold(e, ext) {
			return true
		}
	}
	return false
}

// PathExts are the extensions of pathExt, a PATHEXT value
// (defaultPathExt when empty), in its order: those Windows tries, one after
// the other, on a name without one.
func PathExts(pathExt string) []string {
	if pathExt == "" {
		pathExt = defaultPathExt
	}
	var out []string
	for _, e := range strings.Split(pathExt, ";") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}
