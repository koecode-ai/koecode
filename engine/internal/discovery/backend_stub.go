// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build (!darwin && !windows && !linux) || (darwin && !cgo)

package discovery

func newBackend() Backend { return unsupportedBackend{} }
