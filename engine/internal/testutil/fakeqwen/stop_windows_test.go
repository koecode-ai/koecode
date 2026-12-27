// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// stop asks the fake to stop: Windows has no signal to send a program,
// so its terminal closes (its standard input ends), which stops the CLI
// too.
func stop(r *run) { _ = r.keys.Close() }
