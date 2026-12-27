// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !darwin && !windows

package service

// ForSystem fails: the engine has no service manager on this system.
func ForSystem(System) (Manager, error) { return nil, ErrUnsupported }
