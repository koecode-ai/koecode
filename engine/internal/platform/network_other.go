// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !linux && !(windows && !386) && !(darwin && cgo)

package platform

import "log/slog"

// networkWatched: this build does not watch the system's network.
const networkWatched = false

// watchNetwork: this system does not say, so the network stays unknown.
func watchNetwork(func(NetState, string), func(), *slog.Logger) (stop func()) { return func() {} }
