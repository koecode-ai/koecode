// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// The TCP sockets listening on this machine and who owns them, read the
// way each system allows: libproc on macOS, /proc/net/tcp{,6} on Linux,
// GetExtendedTcpTable on Windows. The engine's loopback rule
// (internal/loopback) decides on this table; this file only reads it.

// SocketFamily is a socket's address family.
type SocketFamily uint8

const (
	// FamilyV4 is IPv4 (127.0.0.1, 0.0.0.0).
	FamilyV4 SocketFamily = 4
	// FamilyV6 is IPv6 (::1, ::).
	FamilyV6 SocketFamily = 6
)

// String is "v4" or "v6", for logs.
func (f SocketFamily) String() string {
	switch f {
	case FamilyV4:
		return "v4"
	case FamilyV6:
		return "v6"
	}
	return "?"
}

// ListenAddr is where a socket listens, as far as dialling 127.0.0.1 or
// ::1 is concerned.
type ListenAddr uint8

const (
	// AddrOther is any other address: the LAN, 127.0.0.2, a link-local
	// one. Dialling 127.0.0.1 or ::1 never reaches it.
	AddrOther ListenAddr = iota
	// AddrLoopback is exactly 127.0.0.1 or ::1.
	AddrLoopback
	// AddrWildcard is 0.0.0.0 or ::, every interface of its family.
	AddrWildcard
)

// SocketOwner is whose process holds a socket.
type SocketOwner uint8

const (
	// OwnerUnknown is a socket whose owner could not be read.
	OwnerUnknown SocketOwner = iota
	// OwnerSelf is a process of the user the engine runs as.
	OwnerSelf
	// OwnerOther is a process of another user (a system service, another
	// account).
	OwnerOther
)

// ListenSocket is one TCP socket in the LISTEN state.
type ListenSocket struct {
	Family SocketFamily
	Addr   ListenAddr
	Port   int
	Owner  SocketOwner
	// Engine is true when this very process holds it: the engine's own
	// port, its forwards, its hooks server.
	Engine bool
}

// ReadListeners lists the TCP sockets listening on this machine. ok is
// false when this system has no reader (macOS built without cgo, other
// systems) or the table could not be read: then nothing is known, and
// nothing may be admitted on it.
func ReadListeners() (sockets []ListenSocket, ok bool) { return readListeners() }
