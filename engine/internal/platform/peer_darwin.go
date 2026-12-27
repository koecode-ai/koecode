// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"

	"golang.org/x/sys/unix"
)

func peerCred(fd int) (PeerCred, error) {
	x, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return PeerCred{}, err
	}
	cred := PeerCred{UID: int(x.Uid)}
	// LOCAL_PEERCRED is kept from connect time, but LOCAL_PEERPID and
	// LOCAL_PEERTOKEN read the peer's socket, which is no longer there once
	// it hung up: ENOTCONN. That is a client that connected and closed before
	// the accept (a probe of whether an engine answers), not one whose pid
	// is hidden.
	pid, err := unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	if errors.Is(err, unix.ENOTCONN) {
		return cred, ErrPeerGone
	}
	if err == nil {
		cred.PID = pid
	}
	if tok, ok := peerAuditToken(fd); ok {
		cred.AuditToken = &tok
		if cred.PID == 0 {
			cred.PID = tok.PID()
		}
	}
	return cred, nil
}

// processCgroup is always "" on macOS: there are no cgroups.
func processCgroup(int) string { return "" }
