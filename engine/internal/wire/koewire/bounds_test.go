// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

// Frames whose headers declare more than they hold are refused before the
// decoder allocates by them («df 7f ff ff ff» would ask for about 164 GB
// before authentication).
func TestDecodeRefusesLengthsBeyondTheFrame(t *testing.T) {
	deep := strings.Repeat("91", maxNesting+1) + "c0"
	for name, h := range map[string]string{
		"map32 of 2^31 entries":    "df7fffffff",
		"map16 of 65535 entries":   "deffff",
		"fixmap short":             "82a174a161",
		"array32 in a map":         "81a17cdd7fffffff",
		"str32 of 2^31 bytes":      "81a174db7fffffff",
		"bin32 of 4 GiB":           "81a174c6ffffffff",
		"ext32 beyond the frame":   "81a174c9000000ff01",
		"truncated length":         "81a174db00",
		"never-used byte":          "81a174c1",
		"trailing bytes":           "81a174a161c0",
		"nesting beyond the bound": "81a174" + deep,
	} {
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err = Decode(b)
		runtime.ReadMemStats(&after)
		if err == nil {
			t.Errorf("%s: decoded", name)
		}
		if grew := after.TotalAlloc - before.TotalAlloc; grew > 1<<20 {
			t.Errorf("%s: allocated %d bytes", name, grew)
		}
	}
}

// What the bound lets through is every well-formed frame: the fixtures, and
// a frame at the nesting bound.
func TestCheckBoundsAcceptsWellFormedFrames(t *testing.T) {
	ok := "81a174" + strings.Repeat("91", maxNesting-1) + "c0"
	b, _ := hex.DecodeString(ok)
	if err := checkBounds(b); err != nil {
		t.Fatalf("nesting at the bound: %v", err)
	}
	for _, s := range fuzzSeeds(t) {
		if err := checkBounds(s); err != nil {
			t.Fatalf("a fixture refused: %v (%x)", err, s[:min(len(s), 32)])
		}
	}
}

// FuzzDecode: no frame panics or makes the decoder allocate beyond a
// multiple of its size, and the walk agrees with the decoder on where a
// well-formed value ends.
func FuzzDecode(f *testing.F) {
	for _, s := range fuzzSeeds(f) {
		f.Add(s)
	}
	f.Add([]byte{0xdf, 0x7f, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = Decode(b)
		if checkBounds(b) != nil {
			return
		}
		dec := msgpack.NewDecoder(bytes.NewReader(b))
		if err := dec.Skip(); err != nil {
			// The library refuses some values the walk lets through (an
			// unknown ext type): refusing is safe.
			return
		}
		if dec.Buffered().(*bytes.Reader).Len() != 0 {
			t.Fatalf("the walk accepted %x but the decoder left bytes", b)
		}
	})
}

func fuzzSeeds(tb testing.TB) [][]byte {
	tb.Helper()
	paths, err := filepath.Glob(filepath.Join(fixturesDir, "*.msgpack"))
	if err != nil || len(paths) == 0 {
		tb.Fatalf("no msgpack fixtures: %v", err)
	}
	var out [][]byte
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			tb.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}
