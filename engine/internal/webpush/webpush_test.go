// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package webpush

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// RFC 8291 §5 and Appendix A, as the RFC prints them (and as the Android
// app's WebPushDecrypterTest uses them).
const (
	rfcPlaintext = "When I grow up, I want to be a watermelon"
	rfcUAPrivate = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"
	rfcUAPublic  = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	rfcASPrivate = "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"
	rfcASPublic  = "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"
	rfcSalt      = "DGv6ra1nlYgDCS1FRnbzlw"
	rfcAuth      = "BTBZMqHH6r4Tts7J_aSIgg"
	rfcMessage   = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml" +
		"mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT" +
		"pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
)

func b64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRFC8291Example(t *testing.T) {
	keys, err := ParseKeys(rfcUAPublic, rfcAuth)
	if err != nil {
		t.Fatal(err)
	}
	sender, err := ecdh.P256().NewPrivateKey(b64(t, rfcASPrivate))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sender.PublicKey().Bytes(), b64(t, rfcASPublic)) {
		t.Fatal("the RFC's sender key pair does not match")
	}
	got, err := encrypt(keys, []byte(rfcPlaintext), sender, b64(t, rfcSalt))
	if err != nil {
		t.Fatal(err)
	}
	if want := b64(t, rfcMessage); !bytes.Equal(got, want) {
		t.Fatalf("not the RFC's message:\n got %s\nwant %s", base64.RawURLEncoding.EncodeToString(got), rfcMessage)
	}
	ua, err := ecdh.P256().NewPrivateKey(b64(t, rfcUAPrivate))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := decrypt(ua, b64(t, rfcAuth), got)
	if err != nil || string(plain) != rfcPlaintext {
		t.Fatalf("the RFC's message decrypts to %q, %v", plain, err)
	}
}

func TestRoundTripFreshKeysAndSalt(t *testing.T) {
	ua, auth, keys := newDevice(t)
	text := []byte(`{"v":1,"id":"a"} — ünïcode`)
	one, err := Encrypt(keys, text)
	if err != nil {
		t.Fatal(err)
	}
	two, err := Encrypt(keys, text)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(one[:HeaderSize], two[:HeaderSize]) {
		t.Fatal("two messages share the salt and the sender's key")
	}
	if len(one) != EncryptedSize(len(text)) {
		t.Fatalf("size %d, want %d", len(one), EncryptedSize(len(text)))
	}
	if rs := binary.BigEndian.Uint32(one[SaltSize:]); rs != RecordSize || one[SaltSize+4] != PublicKeySize || one[SaltSize+5] != 0x04 {
		t.Fatalf("header rs %d idlen %d key %x", rs, one[SaltSize+4], one[SaltSize+5])
	}
	for _, m := range [][]byte{one, two} {
		plain, err := decrypt(ua, auth, m)
		if err != nil || !bytes.Equal(plain, text) {
			t.Fatalf("round trip: %q, %v", plain, err)
		}
	}
	// Another device's secret, or another key, does not open it.
	other, otherAuth, _ := newDevice(t)
	if _, err := decrypt(ua, otherAuth, one); err == nil {
		t.Fatal("opened with another auth secret")
	}
	if _, err := decrypt(other, auth, one); err == nil {
		t.Fatal("opened with another key")
	}
}

func TestEncryptLimits(t *testing.T) {
	_, _, keys := newDevice(t)
	if _, err := Encrypt(keys, bytes.Repeat([]byte("a"), MaxPlaintext)); err != nil {
		t.Fatalf("the longest plaintext: %v", err)
	}
	if _, err := Encrypt(keys, bytes.Repeat([]byte("a"), MaxPlaintext+1)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("one byte over: %v", err)
	}
	if _, err := Encrypt(Keys{}, []byte("a")); !errors.Is(err, ErrBadPublicKey) {
		t.Fatalf("no keys: %v", err)
	}
}

func TestParseKeys(t *testing.T) {
	pub := b64(t, rfcUAPublic)
	offCurve := make([]byte, PublicKeySize)
	offCurve[0], offCurve[32], offCurve[64] = 0x04, 1, 1
	compressed := append([]byte{0x02}, pub[1:33]...)
	enc := base64.RawURLEncoding.EncodeToString
	cases := []struct {
		name, p256dh, auth string
		want               error
	}{
		{"the RFC's keys", rfcUAPublic, rfcAuth, nil},
		{"padded base64url", base64.URLEncoding.EncodeToString(pub), base64.URLEncoding.EncodeToString(b64(t, rfcAuth)), nil},
		{"empty key", "", rfcAuth, ErrBadPublicKey},
		{"not base64", "!!!", rfcAuth, ErrBadPublicKey},
		{"standard base64 alphabet", strings.ReplaceAll(strings.ReplaceAll(rfcUAPublic, "-", "+"), "_", "/"), rfcAuth, ErrBadPublicKey},
		{"64 bytes", enc(pub[:64]), rfcAuth, ErrBadPublicKey},
		{"compressed point", enc(compressed), rfcAuth, ErrBadPublicKey},
		{"off the curve", enc(offCurve), rfcAuth, ErrBadPublicKey},
		{"empty auth", rfcUAPublic, "", ErrBadAuth},
		{"15-byte auth", rfcUAPublic, enc(make([]byte, 15)), ErrBadAuth},
		{"17-byte auth", rfcUAPublic, enc(make([]byte, 17)), ErrBadAuth},
	}
	for _, c := range cases {
		if _, err := ParseKeys(c.p256dh, c.auth); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func newDevice(t *testing.T) (*ecdh.PrivateKey, []byte, Keys) {
	t.Helper()
	ua, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, AuthSize)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	keys, err := ParseKeys(enc(ua.PublicKey().Bytes()), enc(auth))
	if err != nil {
		t.Fatal(err)
	}
	return ua, auth, keys
}

// decrypt is the device's side (RFC 8291 §3.4 and RFC 8188), written apart
// from encrypt so that a round trip checks one against the other.
func decrypt(ua *ecdh.PrivateKey, auth, msg []byte) ([]byte, error) {
	if len(msg) < HeaderSize+1+tagSize || msg[SaltSize+4] != PublicKeySize {
		return nil, errors.New("malformed")
	}
	salt, keyID := msg[:SaltSize], msg[SaltSize+5:HeaderSize]
	as, err := ecdh.P256().NewPublicKey(keyID)
	if err != nil {
		return nil, err
	}
	shared, err := ua.ECDH(as)
	if err != nil {
		return nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), keyID...)
	ikm, _ := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	rec, err := gcm.Open(nil, nonce, msg[HeaderSize:], nil)
	if err != nil {
		return nil, err
	}
	i := bytes.LastIndexFunc(rec, func(r rune) bool { return r != 0 })
	if i < 0 || rec[i] != lastRecord {
		return nil, errors.New("bad padding")
	}
	return rec[:i], nil
}
