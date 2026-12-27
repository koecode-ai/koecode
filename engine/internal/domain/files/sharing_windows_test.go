// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"errors"

	"golang.org/x/sys/windows"
)

// openRefused: Windows refused to open a file while another process
// replaced it (ERROR_SHARING_VIOLATION); the open succeeds once the
// replacement is done.
func openRefused(err error) bool { return errors.Is(err, windows.ERROR_SHARING_VIOLATION) }
