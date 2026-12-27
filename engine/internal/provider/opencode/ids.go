// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// OpenCode's ids (its Identifier.ascending): a prefix, "_", 6 bytes of
// (milliseconds × 0x1000 + a counter within the millisecond) in hex, and
// 14 random base62 characters. The server sorts a session's messages by
// id, so a prompt's messageID must follow the ones the server made before
// it: the same clock and layout keep that order.
const (
	idTimeBytes   = 6
	idRandomLen   = 14
	base62        = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	messagePrefix = "msg"
)

var idClock struct {
	sync.Mutex
	last    int64
	counter int64
}

// NewMessageID is a new id of a user message ("msg_…") in OpenCode's
// ascending format.
func NewMessageID() string { return newID(messagePrefix, time.Now()) }

func newID(prefix string, now time.Time) string {
	ms := now.UnixMilli()
	idClock.Lock()
	if ms != idClock.last {
		idClock.last, idClock.counter = ms, 0
	}
	idClock.counter++
	v := uint64(ms)*0x1000 + uint64(idClock.counter) //nolint:gosec // OpenCode's id format: a millisecond clock packed into bytes on purpose
	idClock.Unlock()
	var tb [idTimeBytes]byte
	for i := range tb {
		tb[i] = byte(v >> (40 - 8*i)) //nolint:gosec // OpenCode's id format: a millisecond clock packed into bytes on purpose
	}
	var rb [idRandomLen]byte
	_, _ = rand.Read(rb[:])
	r := make([]byte, idRandomLen)
	for i, b := range rb {
		r[i] = base62[int(b)%len(base62)]
	}
	return prefix + "_" + hex.EncodeToString(tb[:]) + string(r)
}
