// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "time"

// PollUntil calls done every poll until it reports true, and then returns
// true; false once deadline has passed with done still false.
func PollUntil(deadline time.Time, poll time.Duration, done func() bool) bool {
	for !done() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(poll)
	}
	return true
}
