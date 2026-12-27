// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"net"
	"testing"
)

// A second listener on an address another one holds fails with the
// system's address in use, and only that does.
func TestAddrInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, err = net.Listen("tcp", l.Addr().String())
	if err == nil || !AddrInUse(err) {
		t.Fatalf("a second listener on %s: %v, want the address in use", l.Addr(), err)
	}
	if _, err := net.Listen("tcp", "127.0.0.1:99999"); AddrInUse(err) {
		t.Fatalf("an invalid port taken for one in use: %v", err)
	}
}
