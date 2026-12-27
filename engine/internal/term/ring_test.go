// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"strings"
	"testing"
)

func TestRingKeepsEverythingUntilFull(t *testing.T) {
	r := NewRing(16)
	r.Write([]byte("hello "))
	r.Write([]byte("world"))
	if got := string(r.Bytes()); got != "hello world" {
		t.Fatalf("Bytes = %q", got)
	}
	if got := string(r.Snapshot()); got != "hello world" {
		t.Fatalf("Snapshot = %q", got)
	}
	if r.Total() != 11 || r.Len() != 11 {
		t.Fatalf("Total %d Len %d", r.Total(), r.Len())
	}
}

func TestRingWraps(t *testing.T) {
	r := NewRing(8)
	r.Write([]byte("abcdef"))
	r.Write([]byte("ghij")) // fills to 8, then overwrites 2
	if got := string(r.Bytes()); got != "cdefghij" {
		t.Fatalf("after wrap Bytes = %q", got)
	}
	r.Write([]byte("klmnopq")) // wraps across the end of the buffer
	if got := string(r.Bytes()); got != "jklmnopq" {
		t.Fatalf("after second wrap Bytes = %q", got)
	}
	r.Write([]byte("0123456789")) // larger than the ring
	if got := string(r.Bytes()); got != "23456789" {
		t.Fatalf("after big write Bytes = %q", got)
	}
	if r.Total() != 27 || r.Len() != 8 {
		t.Fatalf("Total %d Len %d", r.Total(), r.Len())
	}
}

func TestRingManySmallWritesMatchTail(t *testing.T) {
	r := NewRing(1000)
	var all bytes.Buffer
	for i := 0; i < 5000; i++ {
		chunk := []byte(strings.Repeat(string(rune('a'+i%26)), 1+i%37))
		all.Write(chunk)
		r.Write(chunk)
	}
	want := all.Bytes()[all.Len()-1000:]
	if !bytes.Equal(r.Bytes(), want) {
		t.Fatal("ring content differs from the tail of the stream")
	}
}

func TestRingSnapshotStartsAtLineAfterOverwrite(t *testing.T) {
	r := NewRing(12)
	r.Write([]byte("first line\nsecond\nthird"))
	if got := string(r.Bytes()); got != "second\nthird" {
		t.Fatalf("Bytes = %q", got)
	}
	// The ring lost output, so its first line may be cut: the snapshot
	// starts at the next line.
	if got := string(r.Snapshot()); got != "third" {
		t.Fatalf("Snapshot = %q, want %q", got, "third")
	}
}

func TestRingSnapshotSkipsBrokenRune(t *testing.T) {
	r := NewRing(5)
	r.Write([]byte("xxñññ")) // ñ is 2 bytes: total 8, keeps the last 5
	snap := r.Snapshot()
	if string(snap) != "ññ" {
		t.Fatalf("Snapshot = %q, want %q", snap, "ññ")
	}
}

func TestRingDefaultCapacity(t *testing.T) {
	if NewRing(0).Cap() != RawTail {
		t.Fatal("default capacity not applied")
	}
	if RawTail < 8192 {
		t.Fatal("raw tail smaller than what the CLI's dialog detection reads")
	}
}
