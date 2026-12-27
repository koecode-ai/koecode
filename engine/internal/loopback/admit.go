// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package loopback

import (
	"slices"
	"sync"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
)

// The admission rule: which ports of this computer's loopback a paired
// device may reach. A port is admitted when a process of the user the
// engine runs as listens on it on loopback. Never the engine itself nor
// any port it keeps (8765, its configured TCP port, the agent servers it
// starts), never below 1024, never a port where only another user listens
// or whose owner cannot be read. The one exception is a port the engine
// offers (Reserved.Offer): its own server of a local page, which it
// listens on at 127.0.0.1 only. It is the only rule: the tunnel and the
// list of ports both ask Admit.

// MinPort is the lowest port the rule admits: below it are the system's
// services.
const MinPort = 1024

// Reason says why a port is or is not admitted. It goes to the log, never
// to the protocol.
type Reason string

const (
	// ReasonAdmitted: a process of the user listens there.
	ReasonAdmitted Reason = "admitted"
	// ReasonBelowMin: the port is below MinPort (or out of range).
	ReasonBelowMin Reason = "below_1024"
	// ReasonEngine: the engine listens there or keeps the port.
	ReasonEngine Reason = "engine"
	// ReasonNotListening: no one listens there on loopback.
	ReasonNotListening Reason = "not_listening"
	// ReasonOtherUser: another user's process listens there.
	ReasonOtherUser Reason = "other_user"
	// ReasonOwnerUnknown: a process listens there whose owner could not be
	// read.
	ReasonOwnerUnknown Reason = "owner_unknown"
	// ReasonNoReader: this system's listening sockets cannot be read.
	ReasonNoReader Reason = "no_reader"
)

// Table is one read of the listening sockets. OK false means there was no
// reader, or it failed: then nothing is admitted.
type Table struct {
	Sockets []platform.ListenSocket
	OK      bool
}

// Families are the address families to dial for an admitted port, IPv6
// first (Vite listens on ::1 only).
var Families = []platform.SocketFamily{platform.FamilyV6, platform.FamilyV4}

// Admit decides on one family of one port: whether dialling its loopback
// address (::1 or 127.0.0.1) reaches a server of the user, and why not.
// A family is admitted when every socket on its loopback address or
// wildcard at that port is the user's, and there is at least one; another
// user's or an unknown owner's socket there refuses it, so the engine
// never dials a port another user could answer on.
func Admit(t Table, keep *Reserved, port int, fam platform.SocketFamily) Reason {
	if keep.Offered(port) {
		if fam == platform.FamilyV4 {
			return ReasonAdmitted
		}
		return ReasonNotListening
	}
	if r := admitPort(t, keep, port); r != "" {
		return r
	}
	return admitFamily(t, port, fam)
}

// AdmitPort decides on a whole port with Admit: the families to dial,
// IPv6 first, and the reason when there is none (the most telling one of
// the families').
func AdmitPort(t Table, keep *Reserved, port int) ([]platform.SocketFamily, Reason) {
	var fams []platform.SocketFamily
	var why Reason
	for _, f := range Families {
		r := Admit(t, keep, port, f)
		if r == ReasonAdmitted {
			fams = append(fams, f)
		} else if why == "" || rank(r) > rank(why) {
			why = r
		}
	}
	if len(fams) > 0 {
		return fams, ReasonAdmitted
	}
	return nil, why
}

// Ports lists the admitted ports, sorted: those with at least one
// admitted family.
func Ports(t Table, keep *Reserved) []int {
	out := keep.offeredPorts()
	if !t.OK {
		slices.Sort(out)
		return out
	}
	for _, s := range t.Sockets {
		if slices.Contains(out, s.Port) {
			continue
		}
		if fams, _ := AdmitPort(t, keep, s.Port); len(fams) > 0 {
			out = append(out, s.Port)
		}
	}
	slices.Sort(out)
	return out
}

// admitPort is the part of the rule about the port as a whole; "" when it
// does not refuse.
func admitPort(t Table, keep *Reserved, port int) Reason {
	switch {
	case port < MinPort || port > 65535:
		return ReasonBelowMin
	case port == pairlink.DefaultPort || keep.Has(port):
		return ReasonEngine
	case !t.OK:
		return ReasonNoReader
	}
	for _, s := range t.Sockets {
		if s.Port == port && s.Engine {
			return ReasonEngine
		}
	}
	return ""
}

// admitFamily is the part of the rule about one family of a port.
func admitFamily(t Table, port int, fam platform.SocketFamily) Reason {
	why := ReasonNotListening
	for _, s := range t.Sockets {
		if s.Port != port || s.Family != fam || s.Addr == platform.AddrOther {
			continue
		}
		switch s.Owner {
		case platform.OwnerOther:
			return ReasonOtherUser
		case platform.OwnerUnknown:
			return ReasonOwnerUnknown
		case platform.OwnerSelf:
			if why == ReasonNotListening {
				why = ReasonAdmitted
			}
		}
	}
	return why
}

// rank orders the refusals by how much they tell.
func rank(r Reason) int {
	switch r {
	case ReasonBelowMin, ReasonEngine, ReasonNoReader:
		return 4
	case ReasonOtherUser:
		return 3
	case ReasonOwnerUnknown:
		return 2
	}
	return 1
}

// Reserved are the ports the engine keeps for itself beyond the ones its
// own process listens on: its configured TCP port, and the ports of the
// servers it starts as children (an agent's app server). They are never
// admitted. It also holds the ports the engine offers (Offer), the only
// ones of its own that are. The zero value is empty; a nil *Reserved
// keeps and offers nothing.
type Reserved struct {
	mu      sync.Mutex
	ports   map[int]int // port → holders
	offered map[int]int // port → holders
}

// Offer admits port, where the engine's own process listens on
// 127.0.0.1 (a local page it serves), until the returned release is
// called. Holders count as with Keep. A port of 0 offers nothing.
func (r *Reserved) Offer(port int) (release func()) {
	if r == nil || port <= 0 {
		return func() {}
	}
	r.mu.Lock()
	if r.offered == nil {
		r.offered = map[int]int{}
	}
	r.offered[port]++
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.offered[port]--; r.offered[port] <= 0 {
				delete(r.offered, port)
			}
		})
	}
}

// Offered reports whether port is offered.
func (r *Reserved) Offered(port int) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.offered[port] > 0
}

// offeredPorts are the ports offered now, in no order.
func (r *Reserved) offeredPorts() []int {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]int, 0, len(r.offered))
	for p := range r.offered {
		out = append(out, p)
	}
	return out
}

// Keep reserves port until the returned release is called. Holders of the
// same port count: it stays reserved until the last one releases it. A
// port of 0 keeps nothing.
func (r *Reserved) Keep(port int) (release func()) {
	if r == nil || port <= 0 {
		return func() {}
	}
	r.mu.Lock()
	if r.ports == nil {
		r.ports = map[int]int{}
	}
	r.ports[port]++
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.ports[port]--; r.ports[port] <= 0 {
				delete(r.ports, port)
			}
		})
	}
}

// Has reports whether port is reserved.
func (r *Reserved) Has(port int) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ports[port] > 0
}

// EngineReserved is the engine's one set of kept ports: the TCP listener
// and every child server with a port of its own put theirs here while they
// live.
var EngineReserved = &Reserved{}
