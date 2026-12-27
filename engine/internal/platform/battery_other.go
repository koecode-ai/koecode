// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && !windows

package platform

import "errors"

// readOnBattery has no power source to read here: mains power.
func readOnBattery() (bool, error) { return false, nil }

// readHasBattery has nothing to read here: the system does not say.
func readHasBattery() (bool, error) { return false, errors.ErrUnsupported }
