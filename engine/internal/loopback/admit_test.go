// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package loopback

import (
	"reflect"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// Shorthands for the tables below.
var (
	v4, v6        = platform.FamilyV4, platform.FamilyV6
	lo, wild, lan = platform.AddrLoopback, platform.AddrWildcard, platform.AddrOther
	self, someone = platform.OwnerSelf, platform.OwnerOther
	unknown       = platform.OwnerUnknown
)

func sock(f platform.SocketFamily, a platform.ListenAddr, port int, o platform.SocketOwner) platform.ListenSocket {
	return platform.ListenSocket{Family: f, Addr: a, Port: port, Owner: o}
}

func engineSock(f platform.SocketFamily, port int) platform.ListenSocket {
	return platform.ListenSocket{Family: f, Addr: lo, Port: port, Owner: self, Engine: true}
}

func TestAdmitPort(t *testing.T) {
	keep := &Reserved{}
	release := keep.Keep(4096) // an agent server the engine started
	defer release()
	keep.Keep(9000) // the configured TCP port

	table := Table{OK: true, Sockets: []platform.ListenSocket{
		sock(v6, lo, 5173, self),                               // Vite: ::1 only
		sock(v4, lo, 3000, self),                               // 127.0.0.1 only
		sock(v4, wild, 8000, self), sock(v6, wild, 8000, self), // every interface
		sock(v6, lo, 5174, self), sock(v4, lo, 5174, someone), // the user on ::1, another on 127.0.0.1
		sock(v4, lo, 5432, someone),                             // another user's only
		sock(v6, wild, 6000, unknown),                           // owner unknown
		sock(v4, lo, 80, self),                                  // below 1024
		sock(v4, lo, 631, self),                                 // below 1024
		sock(v6, lo, 8765, self),                                // 8765, even if not the engine's
		engineSock(v4, 51000),                                   // a forward of the engine
		sock(v6, lo, 51000, self),                               // …and someone on ::1 at the same port
		sock(v4, lo, 4096, self),                                // the agent server, a child of the engine
		sock(v6, wild, 9000, self),                              // the engine's configured port
		sock(v4, lan, 7000, self),                               // 192.168.1.10: not loopback
		sock(v4, wild, 7100, self), sock(v4, lo, 7100, someone), // the user's wildcard, another's loopback
	}}
	cases := []struct {
		port int
		fams []platform.SocketFamily
		why  Reason
	}{
		{5173, []platform.SocketFamily{v6}, ReasonAdmitted},
		{3000, []platform.SocketFamily{v4}, ReasonAdmitted},
		{8000, []platform.SocketFamily{v6, v4}, ReasonAdmitted},
		{5174, []platform.SocketFamily{v6}, ReasonAdmitted}, // never 127.0.0.1
		{5432, nil, ReasonOtherUser},
		{6000, nil, ReasonOwnerUnknown},
		{80, nil, ReasonBelowMin},
		{631, nil, ReasonBelowMin},
		{0, nil, ReasonBelowMin},
		{70000, nil, ReasonBelowMin},
		{8765, nil, ReasonEngine},
		{51000, nil, ReasonEngine},
		{4096, nil, ReasonEngine},
		{9000, nil, ReasonEngine},
		{7000, nil, ReasonNotListening},
		{7100, nil, ReasonOtherUser},
		{12345, nil, ReasonNotListening},
	}
	for _, c := range cases {
		fams, why := AdmitPort(table, keep, c.port)
		if !reflect.DeepEqual(fams, c.fams) || why != c.why {
			t.Errorf("AdmitPort(%d) = %v, %s; want %v, %s", c.port, fams, why, c.fams, c.why)
		}
	}
	if got, want := Ports(table, keep), []int{3000, 5173, 5174, 8000}; !reflect.DeepEqual(got, want) {
		t.Errorf("Ports = %v, want %v", got, want)
	}

	// Admit itself, one family at a time.
	if r := Admit(table, keep, 5174, v4); r != ReasonOtherUser {
		t.Errorf("Admit(5174, v4) = %s", r)
	}
	if r := Admit(table, keep, 5174, v6); r != ReasonAdmitted {
		t.Errorf("Admit(5174, v6) = %s", r)
	}

	// Released, the agent server's port is the user's again.
	release()
	if fams, why := AdmitPort(table, keep, 4096); len(fams) != 1 || why != ReasonAdmitted {
		t.Errorf("after release: AdmitPort(4096) = %v, %s", fams, why)
	}
}

// TestAdmitNoReader: with no reader nothing is admitted, not even a port
// the table would have shown.
func TestAdmitNoReader(t *testing.T) {
	table := Table{OK: false, Sockets: []platform.ListenSocket{sock(v6, lo, 5173, self)}}
	if fams, why := AdmitPort(table, nil, 5173); fams != nil || why != ReasonNoReader {
		t.Errorf("AdmitPort = %v, %s", fams, why)
	}
	if p := Ports(table, nil); p != nil {
		t.Errorf("Ports = %v", p)
	}
	if fams, why := AdmitPort(table, nil, 80); fams != nil || why != ReasonBelowMin {
		t.Errorf("AdmitPort(80) = %v, %s", fams, why)
	}
}

func TestReservedCounts(t *testing.T) {
	var r Reserved
	a := r.Keep(5000)
	b := r.Keep(5000)
	a()
	a() // twice is once
	if !r.Has(5000) {
		t.Fatal("released by the first holder")
	}
	b()
	if r.Has(5000) {
		t.Fatal("still kept")
	}
	r.Keep(0)()
	var nilR *Reserved
	nilR.Keep(1)()
	if nilR.Has(1) {
		t.Fatal("nil keeps")
	}
}

// A port the engine offers (its own server of a local page, on 127.0.0.1)
// is admitted on IPv4 only, even though the engine listens there and with
// no reader of the table, and is listed; released, it is the engine's
// again.
func TestOfferedPort(t *testing.T) {
	keep := &Reserved{}
	table := Table{OK: true, Sockets: []platform.ListenSocket{engineSock(v4, 52000), sock(v4, lo, 3000, self)}}
	if fams, why := AdmitPort(table, keep, 52000); fams != nil || why != ReasonEngine {
		t.Fatalf("before the offer: %v %s", fams, why)
	}
	release := keep.Offer(52000)
	again := keep.Offer(52000)
	for _, tb := range []Table{table, {}} {
		if fams, why := AdmitPort(tb, keep, 52000); !reflect.DeepEqual(fams, []platform.SocketFamily{v4}) || why != ReasonAdmitted {
			t.Errorf("offered (table ok %v): %v %s", tb.OK, fams, why)
		}
	}
	if got := Ports(table, keep); !reflect.DeepEqual(got, []int{3000, 52000}) {
		t.Errorf("ports %v", got)
	}
	if got := Ports(Table{}, keep); !reflect.DeepEqual(got, []int{52000}) {
		t.Errorf("ports without a reader %v", got)
	}
	release()
	release()
	if !keep.Offered(52000) {
		t.Fatal("one holder released the port of two")
	}
	again()
	if fams, why := AdmitPort(table, keep, 52000); fams != nil || why != ReasonEngine {
		t.Fatalf("after the release: %v %s", fams, why)
	}
	var none *Reserved
	none.Offer(1)()
	if none.Offered(1) {
		t.Fatal("a nil Reserved offers")
	}
}
