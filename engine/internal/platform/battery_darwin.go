// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"context"
	"os/exec"
	"time"
)

// readOnBattery asks `pmset -g batt`.
func readOnBattery() (bool, error) {
	out, err := pmsetBatt()
	if err != nil {
		return false, err
	}
	return PMSetOnBattery(out), nil
}

// readHasBattery asks `pmset -g batt`.
func readHasBattery() (bool, error) {
	out, err := pmsetBatt()
	if err != nil {
		return false, err
	}
	return PMSetHasBattery(out), nil
}

// pmsetBatt is what `pmset -g batt` prints: the power source drawn from,
// then one line per battery or UPS.
func pmsetBatt() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
	return string(out), err
}
