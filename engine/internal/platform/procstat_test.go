// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestResidentBytes(t *testing.T) {
	n, ok := ResidentBytes()
	if !ok {
		if runtime.GOOS == "linux" {
			t.Fatal("ResidentBytes not available on Linux")
		}
		t.Skip("ResidentBytes not available in this build")
	}
	// A running Go test binary holds at least a megabyte and far less than
	// a terabyte.
	if n < 1<<20 || n > 1<<40 {
		t.Fatalf("ResidentBytes = %d, not plausible", n)
	}
}

// OpenFDs counts exactly the files this process opens: five more after
// five are opened, and back to where it was once they are closed. The
// count is the whole process's, and in the full suite something else (a
// goroutine an earlier test left, the race detector's runtime) may open or
// close a descriptor while it is taken: an attempt where that happened is
// told apart by the count not coming back to where it was, or the five
// files not counting five, and is run again. The check stays exact: it
// passes only on an attempt that counts five and comes back, and it fails
// when no attempt does (a wrong count is wrong every time).
func TestOpenFDs(t *testing.T) {
	const files, attempts = 5, 20
	var got []string
	for range attempts {
		before, ok := OpenFDs()
		if !ok {
			t.Fatal("OpenFDs not available")
		}
		if before < 3 {
			t.Fatalf("OpenFDs = %d, fewer than stdin, stdout and stderr", before)
		}
		var opened []*os.File
		for range files {
			f, err := os.Open(os.DevNull)
			if err != nil {
				t.Fatal(err)
			}
			opened = append(opened, f)
		}
		after, _ := OpenFDs()
		for _, f := range opened {
			f.Close()
		}
		again, _ := OpenFDs()
		if after-before == files && again == before {
			return
		}
		got = append(got, fmt.Sprintf("%d → %d → %d", before, after, again))
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("OpenFDs never counted %d opened files exactly and back in %d attempts (before → opened → closed): %v", files, attempts, got)
}
