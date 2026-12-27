// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package webpush is the engine's one encrypter of push payloads: Web Push
// message encryption (RFC 8291) with the aes128gcm content coding
// (RFC 8188), to a device's P-256 public key and auth secret
// (docs/push.md, «Payload encryption»). Every push
// platform the relay serves carries the same ciphertext, so there is no
// encrypter per platform.
package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Sizes of RFC 8291 and of the message the engine writes.
const (
	// PublicKeySize is an uncompressed P-256 point (0x04 first).
	PublicKeySize = 65
	// AuthSize is the auth secret.
	AuthSize = 16
	// SaltSize is the salt of the header.
	SaltSize = 16
	// RecordSize is the header's rs: one record holds the whole message.
	RecordSize = 4096
	// HeaderSize is salt, rs, idlen and the sender's key.
	HeaderSize = SaltSize + 4 + 1 + PublicKeySize
	// Overhead is what a message adds to its plaintext: the header, the
	// padding delimiter and the GCM tag.
	Overhead = HeaderSize + 1 + tagSize
	// MaxPlaintext is the longest plaintext one record holds.
	MaxPlaintext = RecordSize - 1 - tagSize

	tagSize = 16
	// lastRecord is the padding delimiter of the last (and only) record.
	lastRecord = 0x02
)

// Errors of ParseKeys and Encrypt.
var (
	ErrBadPublicKey = errors.New("webpush: p256dh is not an uncompressed P-256 point")
	ErrBadAuth      = errors.New("webpush: auth is not 16 bytes")
	ErrTooLong      = errors.New("webpush: plaintext longer than one record")
)

// Keys are a device's subscription keys: its P-256 public key and its auth
// secret.
type Keys struct {
	pub  *ecdh.PublicKey
	auth [AuthSize]byte
}

// ParseKeys reads the keys as KoeWire's PushKeys carries them: unpadded
// base64url (a padded one is taken too). The public key must be a 65-byte
// uncompressed point on P-256, and the secret 16 bytes.
func ParseKeys(p256dh, auth string) (Keys, error) {
	pub, err := decode(p256dh)
	if err != nil || len(pub) != PublicKeySize || pub[0] != 0x04 {
		return Keys{}, ErrBadPublicKey
	}
	key, err := ecdh.P256().NewPublicKey(pub)
	if err != nil {
		return Keys{}, ErrBadPublicKey
	}
	a, err := decode(auth)
	if err != nil || len(a) != AuthSize {
		return Keys{}, ErrBadAuth
	}
	k := Keys{pub: key}
	copy(k.auth[:], a)
	return k, nil
}

// decode reads unpadded base64url, or padded.
func decode(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}

// Encrypt is plaintext encrypted to k (RFC 8291 §3.4): a fresh ephemeral
// key pair and a fresh salt per message, one aes128gcm record of rs
// RecordSize with no padding.
func Encrypt(k Keys, plaintext []byte) ([]byte, error) {
	sender, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	salt := make([]byte, SaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	return encrypt(k, plaintext, sender, salt)
}

// encrypt is Encrypt with the sender's key and the salt given: the RFC's
// example fixes both.
func encrypt(k Keys, plaintext []byte, sender *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if k.pub == nil {
		return nil, ErrBadPublicKey
	}
	if len(plaintext) > MaxPlaintext {
		return nil, ErrTooLong
	}
	shared, err := sender.ECDH(k.pub)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	uaPublic, asPublic := k.pub.Bytes(), sender.PublicKey().Bytes()
	// §3.3: IKM from the ECDH secret and the auth secret, bound to both
	// public keys.
	info := make([]byte, 0, 14+2*PublicKeySize)
	info = append(info, "WebPush: info\x00"...)
	info = append(info, uaPublic...)
	info = append(info, asPublic...)
	ikm, err := hkdf.Key(sha256.New, shared, k.auth[:], string(info), 32)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	// RFC 8188 §2.2 and §2.3: the content key and the nonce.
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("webpush: %w", err)
	}
	out := make([]byte, HeaderSize, HeaderSize+len(plaintext)+1+tagSize)
	copy(out, salt)
	binary.BigEndian.PutUint32(out[SaltSize:], RecordSize)
	out[SaltSize+4] = PublicKeySize
	copy(out[SaltSize+5:], asPublic)
	record := make([]byte, 0, len(plaintext)+1)
	record = append(record, plaintext...)
	record = append(record, lastRecord)
	// The only record has sequence number 0: its nonce is the base nonce.
	return gcm.Seal(out, nonce, record, nil), nil
}

// EncryptedSize is the length of the message Encrypt writes for a
// plaintext of n bytes.
func EncryptedSize(n int) int { return n + Overhead }
