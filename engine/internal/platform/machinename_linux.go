// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "os"

// friendlyName is the pretty hostname (hostnamectl --pretty), "" when
// none is set.
func friendlyName() string {
	b, err := os.ReadFile("/etc/machine-info")
	if err != nil {
		return ""
	}
	return prettyHostname(string(b))
}
