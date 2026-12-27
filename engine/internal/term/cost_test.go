// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// The cost of a terminal's emulator, measured without a clock, so that a
// machine under load or a slow one gives the same: with 120 columns and
// the history full, at most 12 MiB of retained heap; a new 80×24 terminal
// at most 1 MiB; parsing a recording and dumping the full history and the
// screen at most so many allocations (about half again what they take
// now). Their speed is BenchmarkScreenParse's and BenchmarkScreenDump's.
const (
	maxHeapFull  = 12 << 20
	maxHeapFresh = 1 << 20
	maxDumpAlloc = 75_000
)

// maxParseAllocs bounds the allocations of parsing each recording, per
// byte of it.
var maxParseAllocs = map[string]float64{"tui.vt": 0.04, "long.vt.gz": 1.0}

// fullHistory is DefaultScrollback+40 rows of 120 columns, every column used
// and coloured: the history full at its worst (as the emulator benchmark measures).
func fullHistory() []byte {
	var b strings.Builder
	for i := range DefaultScrollback + recordingRows {
		fmt.Fprintf(&b, "\x1b[38;5;%dm%06d\x1b[0m ", i%256, i)
		for j := range 113 / 8 {
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;99mword%03d ", (i+j)%256, j*9%256, j)
		}
		b.WriteString("\x1b[1mxxxxx\x1b[0m\r\n")
	}
	return []byte(b.String())
}

// retained is the heap build's result keeps, after GC.
func retained(build func() *screen) (uint64, *screen) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&before)
	s := build()
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(s)
	if after.HeapAlloc < before.HeapAlloc {
		return 0, s
	}
	return after.HeapAlloc - before.HeapAlloc, s
}

func mib(n uint64) string { return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20)) }

func TestScreenCost(t *testing.T) {
	full := fullHistory()
	heap, s := retained(func() *screen {
		s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
		feed(s, full)
		return s
	})
	runtime.KeepAlive(full) // it was there before; it must not be freed while measuring
	if n := s.historyLen(); n != DefaultScrollback {
		t.Fatalf("history has %d rows, want %d", n, DefaultScrollback)
	}
	t.Logf("heap with the history full (%d×%d): %s", DefaultScrollback, recordingCols, mib(heap))
	if heap > maxHeapFull {
		t.Errorf("heap with the history full = %s, over %s", mib(heap), mib(maxHeapFull))
	}
	fresh, _ := retained(func() *screen { return newScreen(80, 24, DefaultScrollback, nil) })
	t.Logf("heap of a new 80×24 terminal: %.0f KiB", float64(fresh)/1024)
	if fresh > maxHeapFresh {
		t.Errorf("heap of a new terminal = %s, over %s", mib(fresh), mib(maxHeapFresh))
	}

	dumpAllocs := testing.AllocsPerRun(3, func() { _ = s.dump() })
	t.Logf("dump of %d rows and the screen: %.0f allocations (%.1f MiB)", s.historyLen(), dumpAllocs, float64(len(s.dump()))/(1<<20))
	if dumpAllocs > maxDumpAlloc {
		t.Errorf("dump takes %.0f allocations, over %d", dumpAllocs, maxDumpAlloc)
	}

	for name, max := range maxParseAllocs {
		data := readRecording(t, name)
		perByte := testing.AllocsPerRun(2, func() {
			feed(newScreen(recordingCols, recordingRows, DefaultScrollback, nil), data)
		}) / float64(len(data))
		t.Logf("parsing %s: %.4f allocations per byte", name, perByte)
		if perByte > max {
			t.Errorf("parsing %s takes %.4f allocations per byte, over %.4f", name, perByte, max)
		}
	}
}

// truecolorRows is n rows of cols cells, each with a truecolor foreground
// and background of its own: the most ANSI a row can take without marks or
// underline colors.
func truecolorRows(n, cols int) []byte {
	var b strings.Builder
	for i := range n {
		for j := range cols {
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm%c",
				(i+j)%256, (i*3+j)%256, j*7%256, (i*5+j)%256, j*11%256, (i+j*13)%256, 'a'+rune(j%26))
		}
		b.WriteString("\x1b[0m\r\n")
	}
	return []byte(b.String())
}

// maxHeapWorst bounds the heap of a terminal at its worst: the largest size
// (MaxCols×MaxRows), every cell of the history and of both screens in its
// own truecolor, as hostile input could make it.
const maxHeapWorst = 16 << 20

// The history's ANSI is bounded in bytes, not only in rows: without it, a
// truecolor history of 10,000×120 took 45 MiB, one of 1000 columns 371 MiB.
func TestScreenWorstCost(t *testing.T) {
	for _, c := range []struct {
		name       string
		cols, rows int
		data       func() []byte
		written    int // main screen rows the data writes
		maxHeap    uint64
		short      bool // also under -race and -short
	}{
		{"truecolor 120×40", recordingCols, recordingRows, func() []byte { return truecolorRows(3000, recordingCols) }, 3000, maxHeapFull, true},
		{"truecolor at the largest size and the alternate screen", MaxCols, MaxRows, func() []byte {
			d := truecolorRows(1500, MaxCols)
			d = append(d, "\x1b[?1049h"...)
			return append(d, truecolorRows(MaxRows-1, MaxCols)...)
		}, 1500, maxHeapWorst, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !c.short && (raceEnabled || testing.Short()) {
				t.Skip("tens of megabytes of input: not under -race or -short")
			}
			data := c.data()
			heap, s := retained(func() *screen {
				s := newScreen(c.cols, c.rows, DefaultScrollback, nil)
				feed(s, data)
				return s
			})
			runtime.KeepAlive(data)
			t.Logf("heap %s, %d history rows, %s of them as ANSI", mib(heap), s.historyLen(), mib(uint64(s.histBytes)))
			if s.histBytes > maxHistoryBytes {
				t.Errorf("history keeps %s of ANSI, over %s", mib(uint64(s.histBytes)), mib(maxHistoryBytes))
			}
			n := 0
			for _, r := range s.history {
				n += len(r.ansi)
			}
			if n != s.histBytes {
				t.Errorf("history has %d bytes of ANSI, counted %d", n, s.histBytes)
			}
			if !raceEnabled && heap > c.maxHeap {
				t.Errorf("heap %s, over %s", mib(heap), mib(c.maxHeap))
			}
			// The newest rows are the ones kept: row i starts with its
			// own colors, so the oldest one kept tells which it is.
			if len(s.history) == 0 {
				t.Fatal("no history row compacted")
			}
			oldest := c.written + 1 - c.rows - s.historyLen()
			want := fmt.Sprintf("\x1b[0;38;2;%d;%d;0;48;2;", oldest%256, oldest*3%256)
			if got := string(s.history[0].ansi); !strings.HasPrefix(got, want) {
				t.Errorf("the oldest history row starts with %q, want row %d (%q)", got[:min(len(got), 30)], oldest, want)
			}
		})
	}
}

func BenchmarkScreenParse(b *testing.B) {
	for _, name := range []string{"tui.vt", "long.vt.gz"} {
		data := readRecording(b, name)
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				feed(newScreen(recordingCols, recordingRows, DefaultScrollback, nil), data)
			}
		})
	}
}

func BenchmarkScreenDump(b *testing.B) {
	s := newScreen(recordingCols, recordingRows, DefaultScrollback, nil)
	feed(s, fullHistory())
	for b.Loop() {
		_ = s.dump()
	}
}
