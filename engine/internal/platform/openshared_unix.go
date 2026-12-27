// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import "os"

// OpenShared opens path to read it while others write it or delete it:
// what a program does to a file the engine follows. On Unix any open file
// allows that, and a rename over it too.
func OpenShared(path string) (*os.File, error) {
	return os.Open(path) //nolint:gosec // the caller's file, only read
}
