// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GetExtendedTcpTable is not in x/sys/windows.
var procGetExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

const (
	// tcpTableOwnerPIDListener is TCP_TABLE_OWNER_PID_LISTENER.
	tcpTableOwnerPIDListener = 3
	// The sizes of MIB_TCPROW_OWNER_PID and MIB_TCP6ROW_OWNER_PID.
	tcpRowV4Size = 24
	tcpRowV6Size = 56
)

// readListeners reads GetExtendedTcpTable (TCP_TABLE_OWNER_PID_LISTENER)
// for IPv4 and IPv6, and compares each owning process's token user with
// the engine's own. A process whose token cannot be opened (a service,
// another account, access denied) has an unknown owner.
func readListeners() ([]ListenSocket, bool) {
	self, err := tokenSID(windows.GetCurrentProcessToken())
	if err != nil {
		return nil, false
	}
	v4, err4 := extendedTCPTable(windows.AF_INET)
	v6, err6 := extendedTCPTable(windows.AF_INET6)
	if err4 != nil && err6 != nil {
		return nil, false
	}
	owners := map[uint32]SocketOwner{}
	owner := func(pid uint32) SocketOwner {
		if o, ok := owners[pid]; ok {
			return o
		}
		o := processOwner(pid, self)
		owners[pid] = o
		return o
	}
	me := uint32(os.Getpid()) //nolint:gosec // a pid, never negative
	var out []ListenSocket
	add := func(a netip.Addr, port []byte, pid uint32) {
		p := int(binary.BigEndian.Uint16(port))
		if p == 0 {
			return
		}
		fam, addr := classifyListenAddr(a)
		out = append(out, ListenSocket{Family: fam, Addr: addr, Port: p, Owner: owner(pid), Engine: pid == me})
	}
	for i := 0; i+tcpRowV4Size <= len(v4); i += tcpRowV4Size {
		r := v4[i : i+tcpRowV4Size]
		add(netip.AddrFrom4([4]byte(r[4:8])), r[8:10], binary.LittleEndian.Uint32(r[20:24]))
	}
	for i := 0; i+tcpRowV6Size <= len(v6); i += tcpRowV6Size {
		r := v6[i : i+tcpRowV6Size]
		add(netip.AddrFrom16([16]byte(r[0:16])), r[20:22], binary.LittleEndian.Uint32(r[52:56]))
	}
	return out, true
}

// extendedTCPTable returns the rows of the listener table of family af,
// without its leading count.
func extendedTCPTable(af uint32) ([]byte, error) {
	size := uint32(16 << 10)
	for range 4 {
		buf := make([]byte, size)
		r, _, _ := procGetExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)),
			0, uintptr(af), tcpTableOwnerPIDListener, 0)
		switch windows.Errno(r) {
		case 0:
			n := binary.LittleEndian.Uint32(buf[:4])
			row := uint32(tcpRowV4Size)
			if af == windows.AF_INET6 {
				row = tcpRowV6Size
			}
			end := 4 + uint64(n)*uint64(row)
			if end > uint64(len(buf)) {
				return nil, errors.New("GetExtendedTcpTable: short table")
			}
			return buf[4:end], nil
		case windows.ERROR_INSUFFICIENT_BUFFER:
			size += 4 << 10 // room for sockets opened between the calls
		default:
			return nil, windows.Errno(r)
		}
	}
	return nil, errors.New("GetExtendedTcpTable: table keeps growing")
}

// processOwner compares pid's token user with self.
func processOwner(pid uint32, self *windows.SID) SocketOwner {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return OwnerUnknown
	}
	defer windows.CloseHandle(h) //nolint:errcheck // nothing to do on a failed close
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return OwnerUnknown
	}
	defer tok.Close() //nolint:errcheck // nothing to do on a failed close
	sid, err := tokenSID(tok)
	if err != nil {
		return OwnerUnknown
	}
	if sid.Equals(self) {
		return OwnerSelf
	}
	return OwnerOther
}

// tokenSID is the user SID of a token.
func tokenSID(t windows.Token) (*windows.SID, error) {
	u, err := t.GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid, nil
}
