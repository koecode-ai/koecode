// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

import "errors"

// ReadScheduledTask: there is no Task Scheduler off Windows.
func ReadScheduledTask(string) (ScheduledTask, bool, error) {
	return ScheduledTask{}, false, errors.ErrUnsupported
}
