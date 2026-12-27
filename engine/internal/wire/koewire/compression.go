// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"io"
	"unicode/utf8"

	"github.com/vmihailenco/msgpack/v5"
	"github.com/vmihailenco/msgpack/v5/msgpcode"
)

const compressionThreshold = 32 << 10

// CompressFrame chooses the smaller representation of an encoded MessagePack
// frame for a peer that negotiated deflate. The input may be shared by peers.
func CompressFrame(data []byte) []byte {
	if len(data) < compressionThreshold || len(data) > MaxFrameBytes || !IsMessagePack(data) || opaquePayload(data) {
		return data
	}
	var b bytes.Buffer
	b.WriteByte(0xc1)
	b.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data)))) //nolint:gosec // G115: at most MaxFrameBytes, checked above
	w, err := zlib.NewWriterLevel(&b, flate.BestSpeed)
	if err != nil {
		return data
	}
	if _, err = w.Write(data); err != nil || w.Close() != nil || b.Len() >= len(data) {
		return data
	}
	return b.Bytes()
}

// Walk the encoded values without materializing a second frame. Terminal
// output is normally UTF-8 even though carried in bin. Keep opaque binaries
// (including images and archive chunks) in their original representation.
func opaquePayload(data []byte) bool {
	r := bytes.NewReader(data)
	d := msgpack.NewDecoder(r)
	for r.Len() > 0 {
		code, err := d.PeekCode()
		if err != nil {
			return true
		}
		switch {
		case msgpcode.IsFixedMap(code) || code == msgpcode.Map16 || code == msgpcode.Map32:
			_, err = d.DecodeMapLen()
		case msgpcode.IsFixedArray(code) || code == msgpcode.Array16 || code == msgpcode.Array32:
			_, err = d.DecodeArrayLen()
		case msgpcode.IsBin(code):
			var n int
			n, err = d.DecodeBytesLen()
			if err != nil || n < 0 || n > r.Len() {
				return true
			}
			start := len(data) - r.Len()
			payload := data[start : start+n]
			if !utf8.Valid(payload) || bytes.IndexByte(payload, 0) >= 0 {
				return true
			}
			_, err = r.Seek(int64(n), io.SeekCurrent)
		default:
			err = d.Skip()
		}
		if err != nil {
			return true
		}
	}
	return false
}
