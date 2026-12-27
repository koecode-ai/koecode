// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package ids makes the engine's random identifiers and secrets.
package ids

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// UUID is a random UUID (version 4) in lower case, as Claude Code writes
// its session ids.
func UUID() string {
	var b [16]byte
	// crypto/rand.Read never fails; it crashes the program if the system
	// cannot give randomness.
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return format(b)
}

// UpperUUID is UUID in upper case, as the apps write session and message
// ids.
func UpperUUID() string { return strings.ToUpper(UUID()) }

// UpperUUIDOf writes b as a UUID in upper case, its version and variant
// bits as they are.
func UpperUUIDOf(b [16]byte) string { return strings.ToUpper(format(b)) }

func format(b [16]byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Norm is an id as the engine keeps it: trimmed and in lower case. The
// apps write UUIDs in upper case, so every entry point that takes an id
// passes it through Norm first.
func Norm(id string) string { return strings.ToLower(strings.TrimSpace(id)) }

// ErrTaken is the id a client gave to something new that another thing
// already has.
var ErrTaken = errors.New("the id belongs to something else")

// IsUUID reports whether s is a UUID in its text form (8-4-4-4-12
// hexadecimal digits, either case).
func IsUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
	}
	return true
}

// Token is a secret of n random bytes in base64url without padding, fit
// for URLs and links.
func Token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
