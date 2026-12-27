// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

// OptString is s for an optional string field: nil when it is empty.
func OptString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
