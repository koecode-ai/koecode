// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "os"

// Windows has no SIGUSR1.
var dropSignal os.Signal = noSignal{}
