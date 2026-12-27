// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package private tells a test whether a file or folder is private to the
// user, as the engine keeps its data: mode 0600, or 0700 for a folder, on
// Unix; on Windows, where a mode protects nothing, a DACL that gives access
// to the user and SYSTEM only (platform.Secure), its own or inherited from
// a private folder.
package private

import "testing"

// Check fails t for each of paths that is not private to the user (Err).
func Check(t testing.TB, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := Err(p); err != nil {
			t.Error(err)
		}
	}
}
