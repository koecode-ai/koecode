// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !koecode_testapp

package main

// testAppServeHooks changes nothing outside a koecode_testapp build
// (testapp_hooks.go): the load guard reads the machine.
func testAppServeHooks(*serveHooks) {}
