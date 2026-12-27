// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

// EnvKey is what two names of environment variables share when the system
// takes them for the same variable: on Unix, where names are
// case-sensitive, the name itself.
func EnvKey(name string) string { return name }
