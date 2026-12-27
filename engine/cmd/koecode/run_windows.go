// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "os"

// noSignal is a signal the system never delivers: signal.Notify ignores a
// signal it does not know.
type noSignal struct{}

func (noSignal) String() string { return "none" }
func (noSignal) Signal()        {}

// Windows has no SIGWINCH.
var resizeSignal os.Signal = noSignal{}
