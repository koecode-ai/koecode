// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package cpace is the PIN exchange of KoeWire pairing: the balanced
// PAKE CPACE-X25519-SHA512 of draft-irtf-cfrg-cpace-21 in the
// initiator-responder setting, with the key confirmation of its §10.4, and
// KoeCode's parameters on top (koecode.go): the PIN is the PRS and the
// channel identifier CI binds the SHA-256 of both TLS certificates, so a
// machine in the middle with its own certificates never confirms.
//
// The package is pure: it knows nothing of KoeWire, windows or connections. The
// engine plays B (Responder) and the Go clients play A (Initiator). The
// shared vectors in ../protocol/schema/koewire/vectors/pairing-pin.json are checked against
// it (vectors_test.go) and are the reference for the Swift and Kotlin
// clients. Scalar multiplication is the standard library's X25519; only the
// Elligator2 map is written here, over filippo.io/edwards25519/field.
package cpace

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/sha512"
	"errors"

	"filippo.io/edwards25519/field"
)

// Sizes of the group X25519 and the hash SHA-512 (draft §8.1, §9).
const (
	// fieldSize is G_X25519.field_size_bytes: a share and a scalar.
	fieldSize = 32
	// hashBlockSize is H.s_in_bytes of SHA-512.
	hashBlockSize = 128
)

// Domain separation strings of the draft.
var (
	// dsi is G_X25519.DSI.
	dsi = []byte("CPace255")
	// dsiISK is G.DSI || "_ISK".
	dsiISK = []byte("CPace255_ISK")
	// macLabel is the prefix of mac_key (§10.4).
	macLabel = []byte("CPaceMac")
)

// ErrInvalidShare is a share that is not 32 bytes or is a low-order point:
// the scalar multiplication gives the neutral element and the party aborts
// (draft §8.1, scalar_mult_vfy).
var ErrInvalidShare = errors.New("cpace: invalid share")

// prependLen is prepend_len (draft A.1.1): the length as LEB128, then data.
func prependLen(data []byte) []byte {
	n := len(data)
	out := make([]byte, 0, len(data)+3)
	for {
		if n < 128 {
			out = append(out, byte(n))
		} else {
			out = append(out, byte(n&0x7f)|0x80)
		}
		n >>= 7
		if n == 0 {
			break
		}
	}
	return append(out, data...)
}

// lvCat is lv_cat (draft A.1.3): every argument with its length prepended.
func lvCat(args ...[]byte) []byte {
	var out []byte
	for _, a := range args {
		out = append(out, prependLen(a)...)
	}
	return out
}

// generatorString is generator_string (draft A.2): DSI and PRS zero-padded to
// the first hash block, then CI and sid.
func generatorString(dsi, prs, ci, sid []byte, sInBytes int) []byte {
	zpad := max(0, sInBytes-1-len(prependLen(prs))-len(prependLen(dsi)))
	return lvCat(dsi, prs, make([]byte, zpad), ci, sid)
}

// curveA is the Montgomery parameter A = 486662 of Curve25519.
var curveA = mustElement([]byte{0x06, 0x6d, 0x07})

// mustElement decodes a little-endian constant below 2^255−19.
func mustElement(le []byte) *field.Element {
	var b [32]byte
	copy(b[:], le)
	e, err := new(field.Element).SetBytes(b[:])
	if err != nil {
		panic(err)
	}
	return e
}

// elligator2 is map_to_curve_elligator2_curve25519 of RFC 9380 §6.7.1 (Z =
// 2), only the u coordinate (draft §8.1 and A.5): v = −A / (1 + 2r²), and v
// when v³ + Av² + v is a square, −v − A otherwise. The inverse is inv0 (0
// for 0), as in RFC 9380. Constant time.
func elligator2(r *field.Element) *field.Element {
	one := new(field.Element).One()
	den := new(field.Element).Square(r)
	den.Add(den, den)
	den.Add(den, one)
	v := new(field.Element).Invert(den)
	v.Multiply(v, curveA)
	v.Negate(v)

	// gx = v · (v² + A·v + 1)
	gx := new(field.Element).Square(v)
	av := new(field.Element).Multiply(curveA, v)
	gx.Add(gx, av)
	gx.Add(gx, one)
	gx.Multiply(gx, v)
	_, isSquare := new(field.Element).SqrtRatio(gx, one)

	other := new(field.Element).Negate(v)
	other.Subtract(other, curveA)
	return new(field.Element).Select(v, other, isSquare)
}

// decodeUCoordinate is RFC 7748's decodeUCoordinate for 255 bits: the top bit
// is ignored and the value is reduced modulo 2^255−19.
func decodeUCoordinate(b []byte) *field.Element {
	e, err := new(field.Element).SetBytes(b[:fieldSize])
	if err != nil {
		panic(err) // only for a length other than 32
	}
	return e
}

// calculateGenerator is G_X25519.calculate_generator (draft §8.1): the
// generator string hashed with SHA-512 to 32 bytes, decoded as a field
// element and mapped with Elligator2. It returns the generator g encoded.
func calculateGenerator(prs, ci, sid []byte) []byte {
	h := sha512.Sum512(generatorString(dsi, prs, ci, sid, hashBlockSize))
	return elligator2(decodeUCoordinate(h[:fieldSize])).Bytes()
}

// scalarMultVfy is G_X25519.scalar_mult_vfy (draft §8.1): X25519(y, point),
// and ErrInvalidShare when the result is the neutral element (all zeros),
// as for every low-order point, canonical or not.
func scalarMultVfy(y, point []byte) ([]byte, error) {
	if len(y) != fieldSize || len(point) != fieldSize {
		return nil, ErrInvalidShare
	}
	priv, err := ecdh.X25519().NewPrivateKey(y)
	if err != nil {
		return nil, ErrInvalidShare
	}
	pub, err := ecdh.X25519().NewPublicKey(point)
	if err != nil {
		return nil, ErrInvalidShare
	}
	k, err := priv.ECDH(pub)
	if err != nil {
		return nil, ErrInvalidShare
	}
	return k, nil
}

// transcriptIR is transcript_ir (draft §6.1): lv_cat(Ya, ADa) || lv_cat(Yb,
// ADb).
func transcriptIR(ya, ada, yb, adb []byte) []byte {
	return append(lvCat(ya, ada), lvCat(yb, adb)...)
}

// computeISK is the initiator-responder ISK (draft §6.2):
// SHA-512(lv_cat(DSI || "_ISK", sid, K) || transcript_ir(Ya, ADa, Yb, ADb)).
func computeISK(sid, k, ya, ada, yb, adb []byte) []byte {
	h := sha512.New()
	h.Write(lvCat(dsiISK, sid, k))
	h.Write(transcriptIR(ya, ada, yb, adb))
	return h.Sum(nil)
}

// computeMACKey is mac_key = SHA-512("CPaceMac" || sid || ISK) (draft
// §10.4).
func computeMACKey(sid, isk []byte) []byte {
	h := sha512.New()
	h.Write(macLabel)
	h.Write(sid)
	h.Write(isk)
	return h.Sum(nil)
}

// tag is a party's authenticator over the message it sent (draft §10.4):
// HMAC-SHA-512(mac_key, lv_cat(Y, AD)).
func tag(macKey, y, ad []byte) []byte {
	m := hmac.New(sha512.New, macKey)
	m.Write(lvCat(y, ad))
	return m.Sum(nil)
}
