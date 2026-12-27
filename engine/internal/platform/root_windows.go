// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "os"

// clearNonblock has nothing to clear on Windows, where opening a file
// never sets O_NONBLOCK on it.
func clearNonblock(*os.File) {}
