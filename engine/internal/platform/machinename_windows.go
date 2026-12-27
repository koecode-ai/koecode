// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"

	"golang.org/x/sys/windows"
)

// friendlyName is the computer's name as Settings › System › About shows
// it (its DNS host name, which keeps the case it was given), not the
// upper-case NetBIOS name of %COMPUTERNAME%.
func friendlyName() string {
	n := uint32(64)
	for {
		buf := make([]uint16, n)
		err := windows.GetComputerNameEx(windows.ComputerNameDnsHostname, &buf[0], &n)
		if err == nil {
			return windows.UTF16ToString(buf[:n])
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) {
			return ""
		}
	}
}
