// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"strconv"
	"strings"
)

// The parse of Linux's /proc/net/tcp and /proc/net/tcp6, kept apart from
// the reader so its tests run on every system.

// tcpListenState is TCP_LISTEN in /proc/net/tcp's st column.
const tcpListenState = "0A"

// parseProcNetTCP reads the LISTEN rows of a /proc/net/tcp or tcp6 table.
// uid is the engine's effective uid: a row of that uid is OwnerSelf, any
// other OwnerOther. own holds the socket inodes of this very process.
// order is the machine's byte order: the kernel prints each 32-bit word of
// an address as the integer it holds in memory.
//
//	sl  local_address rem_address   st tx_queue:rx_queue tr:tm->when retrnsmt   uid  timeout inode
//	 0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 12345 …
func parseProcNetTCP(table string, uid int, own map[uint64]bool, order binary.ByteOrder) []ListenSocket {
	var out []ListenSocket
	for i, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 10 || f[3] != tcpListenState {
			continue
		}
		hostHex, portHex, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		port, err := strconv.ParseUint(portHex, 16, 16)
		if err != nil || port == 0 {
			continue
		}
		addr, ok := procNetAddr(hostHex, order)
		if !ok {
			continue
		}
		s := ListenSocket{Port: int(port), Owner: OwnerOther}
		s.Family, s.Addr = classifyListenAddr(addr)
		if u, err := strconv.Atoi(f[7]); err != nil {
			s.Owner = OwnerUnknown
		} else if u == uid {
			s.Owner = OwnerSelf
		}
		if inode, err := strconv.ParseUint(f[9], 10, 64); err == nil && inode != 0 && own[inode] {
			s.Engine = true
		}
		out = append(out, s)
	}
	return out
}

// procNetAddr decodes an address of /proc/net/tcp (8 hex digits) or tcp6
// (32): 32-bit words, each printed as the integer it holds in memory.
func procNetAddr(h string, order binary.ByteOrder) (netip.Addr, bool) {
	if len(h) != 8 && len(h) != 32 {
		return netip.Addr{}, false
	}
	raw, err := hex.DecodeString(h)
	if err != nil {
		return netip.Addr{}, false
	}
	b := make([]byte, len(raw))
	for w := 0; w < len(raw); w += 4 {
		order.PutUint32(b[w:], binary.BigEndian.Uint32(raw[w:]))
	}
	a, ok := netip.AddrFromSlice(b)
	return a, ok
}

// classifyListenAddr says which family a listening address serves and
// whether dialling 127.0.0.1 or ::1 reaches it. A v4-mapped address on an
// IPv6 socket (::ffff:127.0.0.1) serves IPv4.
func classifyListenAddr(a netip.Addr) (SocketFamily, ListenAddr) {
	fam := FamilyV6
	if a.Is4() || a.Is4In6() {
		fam = FamilyV4
		a = a.Unmap()
	}
	switch {
	case a.IsUnspecified():
		return fam, AddrWildcard
	case fam == FamilyV4 && a == netip.AddrFrom4([4]byte{127, 0, 0, 1}):
		return fam, AddrLoopback
	case fam == FamilyV6 && a == netip.IPv6Loopback():
		return fam, AddrLoopback
	}
	return fam, AddrOther
}

// socketInode is the inode of a descriptor link such as "socket:[12345]",
// 0 when it is not a socket.
func socketInode(link string) uint64 {
	rest, ok := strings.CutPrefix(link, "socket:[")
	if !ok {
		return 0
	}
	n, err := strconv.ParseUint(strings.TrimSuffix(rest, "]"), 10, 64)
	if err != nil {
		return 0
	}
	return n
}
