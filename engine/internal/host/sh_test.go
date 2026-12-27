// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package host

import (
	"runtime"
	"testing"
)

// needsSh skips a test whose programs are POSIX shell scripts (/bin/sh),
// which Windows does not have. The Windows tests of the same code run
// PowerShell in a pseudoconsole (*_windows_test.go).
func needsSh(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("runs /bin/sh scripts")
	}
}
