// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// FingerprintOf is the SHA-256 of an identity key's SubjectPublicKeyInfo in
// DER: the engine's pairing fingerprint.
func FingerprintOf(spkiDER []byte) [32]byte { return sha256.Sum256(spkiDER) }

// EngineIDOf derives an engine_id from its fingerprint exactly as the engine
// does: a UUID from the first 16 bytes, version 8, RFC 9562 variant, in upper
// case.
func EngineIDOf(fp [32]byte) string {
	var u [16]byte
	copy(u[:], fp[:16])
	u[6] = u[6]&0x0f | 0x80
	u[8] = u[8]&0x3f | 0x80
	return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16]))
}
