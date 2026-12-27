// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// LongPathsEnabled reports whether Windows lets the programs that declare
// it use paths past MAX_PATH (260): LongPathsEnabled set to 1 in
// HKLM\SYSTEM\CurrentControlSet\Control\FileSystem, which only an
// administrator can set. A value that is not there is off.
func LongPathsEnabled() (bool, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\FileSystem`, registry.QUERY_VALUE)
	if err != nil {
		return false, err
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("LongPathsEnabled")
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return v == 1, nil
}
