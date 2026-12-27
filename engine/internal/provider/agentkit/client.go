// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import "runtime/debug"

// What the protocol providers (Codex, ACP, OpenCode) share, written once.

// ClientName and ClientTitle are the engine's name and title in a
// protocol's initialize (its clientInfo).
const (
	ClientName  = "koecode"
	ClientTitle = "KoeCode"
)

// ClientVersion is the engine's version for clientInfo: its module's
// version, "0" for a development build.
func ClientVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "0"
}
