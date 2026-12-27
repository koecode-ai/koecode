// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

// ForSystem returns the manager of this system: a scheduled task.
func ForSystem(sys System) (Manager, error) { return NewSchtasks(sys), nil }
