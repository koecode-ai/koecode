// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && !windows

package platform

import "errors"

// FreeSpace is not measured on this system.
func FreeSpace(string) (uint64, error) {
	return 0, errors.New("platform: free space not supported on this system")
}

// VolumeID is not read on this system: every path counts as one disk.
func VolumeID(string) (string, error) {
	return "", errors.New("platform: volumes not supported on this system")
}
