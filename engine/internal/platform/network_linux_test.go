// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

import (
	"encoding/binary"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// routeMsg is a route of a dump (RTM_NEWROUTE): its rtmsg, and the table
// in RTA_TABLE when attrTable is not 0.
func routeMsg(typ uint16, rt syscall.RtMsg, attrTable uint32) syscall.NetlinkMessage {
	data := make([]byte, syscall.SizeofRtMsg)
	*(*syscall.RtMsg)(unsafe.Pointer(&data[0])) = rt
	if attrTable != 0 {
		attr := make([]byte, syscall.SizeofRtAttr+4)
		binary.NativeEndian.PutUint16(attr[0:], uint16(len(attr)))
		binary.NativeEndian.PutUint16(attr[2:], syscall.RTA_TABLE)
		binary.NativeEndian.PutUint32(attr[4:], attrTable)
		data = append(data, attr...)
	}
	return syscall.NetlinkMessage{Header: syscall.NlMsghdr{Type: typ}, Data: data}
}

func TestDefaultRouteIn(t *testing.T) {
	def := func(table uint8) syscall.RtMsg {
		return syscall.RtMsg{Family: syscall.AF_INET, Table: table, Type: syscall.RTN_UNICAST}
	}
	linkDown := def(syscall.RT_TABLE_MAIN)
	linkDown.Flags = unix.RTNH_F_LINKDOWN
	unreachable := def(syscall.RT_TABLE_MAIN)
	unreachable.Type = syscall.RTN_UNREACHABLE
	subnet := def(syscall.RT_TABLE_MAIN)
	subnet.Dst_len = 24
	v6 := def(syscall.RT_TABLE_MAIN)
	v6.Family = syscall.AF_INET6
	for _, c := range []struct {
		name string
		msgs []syscall.NetlinkMessage
		want bool
	}{
		{"main table", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, def(syscall.RT_TABLE_MAIN), 0)}, true},
		{"main table in RTA_TABLE", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, def(syscall.RT_TABLE_MAIN), syscall.RT_TABLE_MAIN)}, true},
		{"IPv6", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, v6, 0)}, true},
		{"another table", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, def(52), 0)}, false},
		{"a table above 255", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, def(252), 1000)}, false},
		{"its link down", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, linkDown, 0)}, false},
		{"unreachable", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, unreachable, 0)}, false},
		{"a subnet only", []syscall.NetlinkMessage{routeMsg(syscall.RTM_NEWROUTE, subnet, 0)}, false},
		{"a removed route", []syscall.NetlinkMessage{routeMsg(syscall.RTM_DELROUTE, def(syscall.RT_TABLE_MAIN), 0)}, false},
		{"a short message", []syscall.NetlinkMessage{{Header: syscall.NlMsghdr{Type: syscall.RTM_NEWROUTE}, Data: []byte{0}}}, false},
		{"none", nil, false},
		{"a subnet, then the default", []syscall.NetlinkMessage{
			routeMsg(syscall.RTM_NEWROUTE, subnet, 0),
			routeMsg(syscall.RTM_NEWROUTE, def(syscall.RT_TABLE_MAIN), 0),
		}, true},
	} {
		if got := defaultRouteIn(c.msgs); got != c.want {
			t.Errorf("%s: defaultRouteIn = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestReadDefaultRoute reads this machine's routing table: it is read,
// whatever it holds.
func TestReadDefaultRoute(t *testing.T) {
	route, err := readDefaultRoute()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("a default route in the main table: %v", route)
}
