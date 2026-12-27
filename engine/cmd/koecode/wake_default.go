// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !e2e

package main

// e2eServeHooks changes nothing outside the end-to-end build (wake_e2e.go).
func e2eServeHooks(*serveHooks) {}
