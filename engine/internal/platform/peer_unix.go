// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import "net"

// PeerCredentials reads the credentials of the process at the other end of a
// Unix socket connection (Linux SO_PEERCRED; macOS LOCAL_PEERCRED,
// LOCAL_PEERPID and LOCAL_PEERTOKEN). They are those of the process that
// connected, fixed at connect time.
func PeerCredentials(c net.Conn) (PeerCred, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return PeerCred{}, ErrNotUnix
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return PeerCred{}, err
	}
	var cred PeerCred
	var credErr error
	if err := raw.Control(func(fd uintptr) { cred, credErr = peerCred(int(fd)) }); err != nil {
		return PeerCred{}, err
	}
	return cred, credErr
}
