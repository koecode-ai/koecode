// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"encoding/binary"
	"errors"
)

// maxNesting bounds how deep a frame's arrays and maps may nest. KoeWire frames
// are a few levels deep; this only stops a frame built to recurse.
const maxNesting = 64

// errFrameBounds: a MessagePack frame whose headers declare more than the
// frame holds, or that nests too deep.
var errFrameBounds = errors.New("wire: msgpack: a length exceeds the frame or it nests too deep")

// checkBounds walks a MessagePack frame without decoding it and fails when a
// declared length cannot fit in what is left of the frame: an array needs at
// least a byte per element, a map two per entry, a string, bin or ext its
// whole payload. The decoder sizes its allocations from those headers, so a
// five-byte frame declaring a map of 2^31 entries would ask it for about
// 164 GB before any authentication. After this check every allocation is
// bounded by the frame's size. The frame must be exactly one value.
func checkBounds(b []byte) error {
	n, err := skipValue(b, 0)
	if err != nil {
		return err
	}
	if n != len(b) {
		return errFrameBounds
	}
	return nil
}

// skipValue returns the size of the value at the start of b.
func skipValue(b []byte, depth int) (int, error) {
	if len(b) == 0 {
		return 0, errFrameBounds
	}
	c := b[0]
	switch {
	case c <= 0x7f, c >= 0xe0, c == 0xc0, c == 0xc2, c == 0xc3:
		return 1, nil // fixint, negative fixint, nil, false, true
	case c >= 0x80 && c <= 0x8f:
		return skipItems(b, 1, uint64(c&0x0f), 2, depth)
	case c >= 0x90 && c <= 0x9f:
		return skipItems(b, 1, uint64(c&0x0f), 1, depth)
	case c >= 0xa0 && c <= 0xbf:
		return payload(b, 1, uint64(c&0x1f))
	}
	switch c {
	case 0xcc, 0xd0:
		return fixed(b, 2)
	case 0xcd, 0xd1:
		return fixed(b, 3)
	case 0xca, 0xce, 0xd2:
		return fixed(b, 5)
	case 0xcb, 0xcf, 0xd3:
		return fixed(b, 9)
	case 0xd4, 0xd5, 0xd6, 0xd7, 0xd8: // fixext 1, 2, 4, 8, 16
		return fixed(b, 2+1<<(c-0xd4))
	case 0xc4, 0xd9: // bin 8, str 8
		return sized(b, 1, 0)
	case 0xc5, 0xda: // bin 16, str 16
		return sized(b, 2, 0)
	case 0xc6, 0xdb: // bin 32, str 32
		return sized(b, 4, 0)
	case 0xc7: // ext 8: length, type, data
		return sized(b, 1, 1)
	case 0xc8:
		return sized(b, 2, 1)
	case 0xc9:
		return sized(b, 4, 1)
	case 0xdc, 0xdd: // array 16, 32
		w := 2 + int(c-0xdc)*2
		n, err := length(b, w)
		if err != nil {
			return 0, err
		}
		return skipItems(b, 1+w, n, 1, depth)
	case 0xde, 0xdf: // map 16, 32
		w := 2 + int(c-0xde)*2
		n, err := length(b, w)
		if err != nil {
			return 0, err
		}
		return skipItems(b, 1+w, n, 2, depth)
	}
	return 0, errFrameBounds // 0xc1, never used
}

func fixed(b []byte, size int) (int, error) {
	if len(b) < size {
		return 0, errFrameBounds
	}
	return size, nil
}

// length reads the big-endian length of w bytes after the format byte.
func length(b []byte, w int) (uint64, error) {
	if len(b) < 1+w {
		return 0, errFrameBounds
	}
	switch w {
	case 1:
		return uint64(b[1]), nil
	case 2:
		return uint64(binary.BigEndian.Uint16(b[1:])), nil
	}
	return uint64(binary.BigEndian.Uint32(b[1:])), nil
}

// sized is a str, bin or ext: a length of w bytes, extra bytes (the ext
// type), then the payload.
func sized(b []byte, w, extra int) (int, error) {
	n, err := length(b, w)
	if err != nil {
		return 0, err
	}
	return payload(b, 1+w+extra, n)
}

// payload is a value of head bytes followed by n bytes.
func payload(b []byte, head int, n uint64) (int, error) {
	if head > len(b) || n > uint64(len(b)-head) { //nolint:gosec // len(b)-head is not negative here
		return 0, errFrameBounds
	}
	return head + int(n), nil //nolint:gosec // n fits: it is at most len(b)-head
}

// skipItems walks n elements (per values each: 1 for an array, 2 for a map)
// after a header of head bytes, refusing a count the rest cannot hold.
func skipItems(b []byte, head int, n uint64, per int, depth int) (int, error) {
	if depth >= maxNesting || head > len(b) || n > uint64(len(b)-head)/uint64(per) { //nolint:gosec // len(b)-head is not negative here, per is 1 or 2
		return 0, errFrameBounds
	}
	off := head
	for i := uint64(0); i < n*uint64(per); i++ { //nolint:gosec // per is 1 or 2, and n*per is at most len(b)
		size, err := skipValue(b[off:], depth+1)
		if err != nil {
			return 0, err
		}
		off += size
	}
	return off, nil
}
