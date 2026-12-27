// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

// KoeWireResyncBufferSize is how many events the server keeps for a resync.
const KoeWireResyncBufferSize = 1000

// ringEntry is one sequenced frame kept for resync.
type ringEntry[T any] struct {
	seq uint64
	v   T
}

// ring is a sequence number and the last frames it numbered: the events
// with their Topic, for resync. It is not safe for concurrent use: the
// server guards it with its lock, held from the assignment of a seq
// until the frame is queued on every connection, so that frames reach each
// connection in seq order.
type ring[T any] struct {
	last    uint64
	entries []ringEntry[T] // oldest first, at most size entries
	size    int
}

func newRing[T any](size int) *ring[T] {
	if size <= 0 {
		size = KoeWireResyncBufferSize
	}
	return &ring[T]{size: size}
}

// next assigns the next seq.
func (r *ring[T]) next() uint64 {
	r.last++
	return r.last
}

// store keeps a frame in the ring, dropping the oldest one when it is full.
func (r *ring[T]) store(seq uint64, v T) {
	if len(r.entries) == r.size {
		copy(r.entries, r.entries[1:])
		r.entries = r.entries[:r.size-1]
	}
	r.entries = append(r.entries, ringEntry[T]{seq: seq, v: v})
}

// after returns the buffered frames after lastSeq, oldest first. complete is
// false when the ring cannot tell what came after lastSeq: some of it fell
// out of the ring, or lastSeq is beyond the current seq (another run of the
// engine numbered it).
func (r *ring[T]) after(lastSeq uint64) (out []ringEntry[T], complete bool) {
	if lastSeq > r.last {
		return nil, false
	}
	if lastSeq < r.last && (len(r.entries) == 0 || r.entries[0].seq > lastSeq+1) {
		return nil, false
	}
	for _, e := range r.entries {
		if e.seq > lastSeq {
			out = append(out, e)
		}
	}
	return out, true
}
