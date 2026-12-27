// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"
)

func TestByReachPutsTheListeningAddressFirst(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	// A port nobody listens on: refused at once.
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := closed.Addr().String()
	closed.Close()

	in := []string{dead, "192.0.2.1:8765", ln.Addr().String()} // 192.0.2.1: TEST-NET-1, unrouted
	start := time.Now()
	got := byReach(context.Background(), in)
	want := []string{ln.Addr().String(), dead, "192.0.2.1:8765"}
	if !slices.Equal(got, want) {
		t.Fatalf("byReach = %v, want %v", got, want)
	}
	if d := time.Since(start); d >= probeTimeout {
		t.Fatalf("byReach waited %v for the unreachable addresses", d)
	}
}

func TestByReachKeepsTheOrderWhenNoneAnswers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	in := []string{"192.0.2.1:8765", "192.0.2.2:8765"}
	if got := byReach(ctx, in); !slices.Equal(got, in) {
		t.Fatalf("byReach = %v, want %v", got, in)
	}
}
