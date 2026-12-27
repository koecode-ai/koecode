// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"bytes"
	"compress/zlib"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"io"
	randv2 "math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestFrameCompression(t *testing.T) {
	// Unknown types must work without registration. Use a str16 at every size
	// around the threshold so changing the text length changes only its bytes.
	frame := func(n int) []byte { return mp(t, map[string]any{"type": "future", "text": strings.Repeat("X", n)}) }
	overhead := len(frame(1000)) - 1000
	for _, n := range []int{compressionThreshold - 1, compressionThreshold, compressionThreshold + 1, MaxFrameBytes} {
		size := n - overhead
		if n == MaxFrameBytes {
			size -= 2 // str32 has two more length bytes than str16.
		}
		raw := frame(size)
		if len(raw) != n {
			t.Fatal(len(raw))
		}
		got := CompressFrame(raw)
		if n < compressionThreshold {
			if !bytes.Equal(raw, got) {
				t.Fatal("compressed below threshold")
			}
		} else if !bytes.Equal(raw, inflateFrame(t, got)) {
			t.Fatalf("changed %d", n)
		}
	}
	noise := make([]byte, compressionThreshold)
	rand.Read(noise)
	plain := mp(t, map[string]any{"text": string(noise)})
	if !bytes.Equal(plain, CompressFrame(plain)) {
		t.Fatal("expanded")
	}
	for _, payload := range [][]byte{append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, compressionThreshold)...), {0x1f, 0x8b, 8}, []byte("GIF89a\x01\x00")} {
		raw := mp(t, map[string]any{"nested": []any{map[string]any{"blob": payload}}, "text": strings.Repeat("x", compressionThreshold)})
		if !bytes.Equal(raw, CompressFrame(raw)) {
			t.Fatal("wrapped opaque payload")
		}
	}
}

func TestCompressionVector(t *testing.T) {
	wire, err := base64.StdEncoding.DecodeString("wQAAkAB4nO3GsQkAMAgAsF3oZR7QCxw6Cf4/+EdJpmTXfVMnUkRERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERERETk3ywD29KV")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(inflateFrame(t, wire), bytes.Repeat([]byte("KoeWire\r\n"), 4096)) {
		t.Fatal("bad vector")
	}
}

func inflateFrame(t *testing.T, data []byte) []byte {
	t.Helper()
	if data[0] != 0xc1 {
		t.Fatal("missing marker")
	}
	r, err := zlib.NewReader(bytes.NewReader(data[5:]))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, MaxFrameBytes+1))
	if err != nil || len(out) != int(binary.BigEndian.Uint32(data[1:])) {
		t.Fatal("invalid frame", err)
	}
	return out
}

func TestCompressedTerminalSnapshot(t *testing.T) {
	raw := bytes.Repeat([]byte("\x1b[34mtest\r\n"), 5000)
	msg := RPCTerminalSubscribe.NewResult("test", &TerminalSubscribeResult{Buffer: raw, Cols: 120, Rows: 40})
	frame, err := Encode(NewFrame(msg))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(frame, inflateFrame(t, CompressFrame(frame))) {
		t.Fatal("snapshot changed")
	}
}

// Each shared vector is the SHA-256 of the original MessagePack frame
// followed by the exact envelope emitted by the engine. Regenerate with
// go test ./internal/wire/koewire -run TestLargeCompressionVectors -update.
func TestLargeCompressionVectors(t *testing.T) {
	dir := filepath.Join(fixturesDir, "../vectors/deflate")
	if *update {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []int{32 << 10, 128 << 10, 128<<10 + 1, 300000, 300 << 10, MaxFrameBytes} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			// Avoid tiny repeating inputs that never exercise the decoder's staging buffers.
			rng := randv2.New(randv2.NewPCG(42, uint64(size)))
			var rows strings.Builder
			for i := 0; rows.Len() < size; i++ {
				rows.WriteString(strconv.Itoa(i) + " src/" + strconv.FormatUint(rng.Uint64(), 16) + ".go " +
					strconv.Itoa(rng.IntN(10000)) + " ms\r\n")
			}
			text := rows.String()
			frame := func(n int) []byte { return mp(t, map[string]any{"type": "fixture", "text": text[:n]}) }
			overhead := len(frame(size)) - size
			raw := frame(size - overhead)
			if len(raw) != size {
				t.Fatal(len(raw))
			}
			path := filepath.Join(dir, strconv.Itoa(size)+".bin")
			digest := sha256.Sum256(raw)
			if *update {
				wire := CompressFrame(raw)
				if len(wire) >= size || wire[0] != 0xc1 {
					t.Fatalf("expected compressed frame, got %d bytes, header %x, opaque %v", len(wire), wire[:5], opaquePayload(raw))
				}
				if err := os.WriteFile(path, append(digest[:], wire...), 0644); err != nil {
					t.Fatal(err)
				}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(data) < sha256.Size+6 || !bytes.Equal(data[:sha256.Size], digest[:]) || !bytes.Equal(inflateFrame(t, data[sha256.Size:]), raw) {
				t.Fatal("invalid compressed fixture")
			}
		})
	}
}
