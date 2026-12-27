// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"net"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// Waiters is how many SendWait calls are waiting for room on c.
func (c *Conn) Waiters() int { return int(c.waiters.Load()) }

// EditPeer edits the local peer's credentials as they are read, and
// replaces the process table the peer is looked up in, until the test
// ends.
func EditPeer(t testing.TB, edit func(platform.PeerCred) platform.PeerCred, procs platform.ProcTable) {
	oldCred, oldProcs := peerCredentials, peerProcs
	peerCredentials = func(c net.Conn) (platform.PeerCred, error) {
		cred, err := oldCred(c)
		return edit(cred), err
	}
	peerProcs = procs
	t.Cleanup(func() { peerCredentials, peerProcs = oldCred, oldProcs })
}
