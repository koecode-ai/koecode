// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "testing"

func TestParseProcStat(t *testing.T) {
	line := []byte("1234 (my (odd) cmd) S 1 1230 1234 0 -1 4194560 100 0 0 0 0 0 0 0 20 0 1 0 98765 1000 100\n")
	info, err := parseProcStat(line)
	if err != nil {
		t.Fatal(err)
	}
	if info.Start != 98765 || info.Zombie || info.PPID != 1 || info.PGID != 1230 || info.SID != 1234 {
		t.Fatalf("got %+v", info)
	}
	z, _ := parseProcStat([]byte("1 (x) Z 1 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 5 0 0"))
	if !z.Zombie || z.Start != 5 {
		t.Fatalf("zombie got %+v", z)
	}
}

func TestParseProcSession(t *testing.T) {
	sid, zombie, ok := parseProcSession([]byte("1234 (my (odd) cmd) S 1 1300 1200 0 -1 4194560\n"))
	if !ok || sid != 1200 || zombie {
		t.Fatalf("got %d %v %v", sid, zombie, ok)
	}
	if _, zombie, ok := parseProcSession([]byte("1 (x) Z 1 1 7 0")); !ok || !zombie {
		t.Fatalf("zombie got %v %v", zombie, ok)
	}
	if _, _, ok := parseProcSession([]byte("1 (x) S 1")); ok {
		t.Fatal("short line parsed")
	}
}
