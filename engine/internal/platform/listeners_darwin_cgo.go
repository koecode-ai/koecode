// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package platform

/*
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <arpa/inet.h>
#include <libproc.h>
#include <sys/proc_info.h>

typedef struct {
	int vflag;
	unsigned char a4[4];
	unsigned char a6[16];
	int port;
	int pid;
} koe_listener;

// koe_listeners fills out with up to max TCP sockets in LISTEN held by the
// processes whose effective uid is uid. It returns how many it found (which
// may be more than max: then the caller asks again with more room), or -1
// when the process list cannot be read.
static int koe_listeners(uid_t uid, koe_listener *out, int max) {
	int bytes = proc_listpids(PROC_UID_ONLY, uid, NULL, 0);
	if (bytes <= 0) return -1;
	// Room for processes started between the two calls.
	bytes += 64 * sizeof(pid_t);
	pid_t *pids = malloc(bytes);
	if (pids == NULL) return -1;
	bytes = proc_listpids(PROC_UID_ONLY, uid, pids, bytes);
	if (bytes <= 0) { free(pids); return -1; }
	int npids = bytes / sizeof(pid_t);
	int found = 0;
	for (int i = 0; i < npids; i++) {
		pid_t pid = pids[i];
		if (pid <= 0) continue;
		int size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
		if (size <= 0) continue;
		size += 32 * PROC_PIDLISTFD_SIZE;
		struct proc_fdinfo *fds = malloc(size);
		if (fds == NULL) continue;
		size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, size);
		int nfds = size > 0 ? size / PROC_PIDLISTFD_SIZE : 0;
		for (int j = 0; j < nfds; j++) {
			if (fds[j].proc_fdtype != PROX_FDTYPE_SOCKET) continue;
			struct socket_fdinfo si;
			if (proc_pidfdinfo(pid, fds[j].proc_fd, PROC_PIDFDSOCKETINFO, &si, sizeof(si)) != sizeof(si)) continue;
			if (si.psi.soi_kind != SOCKINFO_TCP) continue;
			if (si.psi.soi_proto.pri_tcp.tcpsi_state != TSI_S_LISTEN) continue;
			if (found < max) {
				struct in_sockinfo *ini = &si.psi.soi_proto.pri_tcp.tcpsi_ini;
				koe_listener *l = &out[found];
				l->vflag = ini->insi_vflag;
				memcpy(l->a4, &ini->insi_laddr.ina_46.i46a_addr4, 4);
				memcpy(l->a6, &ini->insi_laddr.ina_6, 16);
				l->port = ntohs((uint16_t)ini->insi_lport);
				l->pid = pid;
			}
			found++;
		}
		free(fds);
	}
	free(pids);
	return found;
}
*/
import "C"

import (
	"net/netip"
	"os"
	"unsafe"
)

// readListeners walks the descriptors of the user's own processes with
// libproc (proc_listpids by uid, PROC_PIDFDSOCKETINFO on each socket).
// Without root the kernel shows no other user's descriptors, so another
// user's sockets are absent from the table: the rule admits a family only
// where it saw a socket of the user, and so fails closed.
func readListeners() ([]ListenSocket, bool) {
	uid := C.uid_t(os.Geteuid())
	self := os.Getpid()
	for room := 512; ; room *= 4 {
		buf := (*C.koe_listener)(C.malloc(C.size_t(room) * C.size_t(unsafe.Sizeof(C.koe_listener{}))))
		if buf == nil {
			return nil, false
		}
		n := int(C.koe_listeners(uid, buf, C.int(room)))
		if n < 0 {
			C.free(unsafe.Pointer(buf))
			return nil, false
		}
		if n > room && room < 1<<20 {
			C.free(unsafe.Pointer(buf))
			continue
		}
		n = min(n, room)
		rows := unsafe.Slice(buf, n)
		out := make([]ListenSocket, 0, n)
		for _, r := range rows {
			out = append(out, darwinListener(int(r.vflag), *(*[4]byte)(unsafe.Pointer(&r.a4)),
				*(*[16]byte)(unsafe.Pointer(&r.a6)), int(r.port), int(r.pid) == self)...)
		}
		C.free(unsafe.Pointer(buf))
		return out, true
	}
}

// The inpcb's vflag (INI_IPV4, INI_IPV6 in <sys/proc_info.h>).
const (
	iniIPv4 = 0x1
	iniIPv6 = 0x2
)

// darwinListener turns one libproc socket into the table's rows. An IPv6
// socket bound to :: without IPV6_V6ONLY carries both flags and serves
// both families.
func darwinListener(vflag int, a4 [4]byte, a6 [16]byte, port int, engine bool) []ListenSocket {
	row := func(a netip.Addr) ListenSocket {
		fam, addr := classifyListenAddr(a)
		return ListenSocket{Family: fam, Addr: addr, Port: port, Owner: OwnerSelf, Engine: engine}
	}
	if port <= 0 {
		return nil
	}
	if vflag&iniIPv6 != 0 {
		v6 := netip.AddrFrom16(a6)
		out := []ListenSocket{row(v6)}
		if vflag&iniIPv4 != 0 && v6.IsUnspecified() {
			out = append(out, row(netip.IPv4Unspecified()))
		}
		return out
	}
	if vflag&iniIPv4 != 0 {
		return []ListenSocket{row(netip.AddrFrom4(a4))}
	}
	return nil
}
