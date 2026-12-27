// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package providertest

import (
	"os"
	"path/filepath"
)

// AbsPath is an absolute path of this system made of elem, for a test's
// made-up folder: /elem[0]/elem[1]…, on Windows on the temporary folder's
// drive (C:\elem[0]\…).
func AbsPath(elem ...string) string {
	root := filepath.VolumeName(os.TempDir()) + string(filepath.Separator)
	return filepath.Join(append([]string{root}, elem...)...)
}
