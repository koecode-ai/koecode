// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix && !(darwin && cgo)

package platform

import "os"

// openFDs counts the entries of fdDir, the folder that lists this
// process's descriptors, less the one reading it.
func openFDs() (int64, bool) {
	d, err := os.Open(fdDir)
	if err != nil {
		return 0, false
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return 0, false
	}
	return int64(len(names)) - 1, true
}
