// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestParseStatm(t *testing.T) {
	n, ok := parseStatm([]byte("5120 2048 300 100 0 900 0\n"), 4096)
	if !ok || n != 2048*4096 {
		t.Fatalf("parseStatm = %d, %v", n, ok)
	}
	if _, ok := parseStatm([]byte("5120\n"), 4096); ok {
		t.Fatal("parseStatm accepted a short line")
	}
	if _, ok := parseStatm([]byte("5120 x\n"), 4096); ok {
		t.Fatal("parseStatm accepted a non-number")
	}
}
