// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"
)

// The release key file of the repository is either UNSET or a valid key.
func TestRepositoryKeyFile(t *testing.T) {
	data, err := os.ReadFile("../../packaging/keys/release.pub")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseKeyFile(data); err != nil && !errors.Is(err, ErrKeyUnset) {
		t.Fatalf("packaging/keys/release.pub: %v", err)
	}
}

func TestKeyFile(t *testing.T) {
	current, _, _ := ed25519.GenerateKey(nil)
	next, _, _ := ed25519.GenerateKey(nil)
	third, _, _ := ed25519.GenerateKey(nil)
	file := "# comment\n\n" + EncodePublicKey(current) + "\n# the next key\n " + EncodePublicKey(next) + " \n# trailing\n"
	got, err := ParseKeyFile([]byte(file))
	if err != nil || len(got) != 2 || !got[0].Equal(current) || !got[1].Equal(next) {
		t.Fatalf("ParseKeyFile = %v, %v; want the current key, then the next", got, err)
	}
	if _, err := ParseKeyFile([]byte("# c\nUNSET\n")); !errors.Is(err, ErrKeyUnset) {
		t.Fatalf("UNSET: %v", err)
	}
	bad := map[string]string{
		"one key alone":    EncodePublicKey(current) + "\n",
		"three keys":       file + EncodePublicKey(third) + "\n",
		"the same key":     EncodePublicKey(current) + "\n" + EncodePublicKey(current) + "\n",
		"a short key":      EncodePublicKey(current) + "\nAAAA\n",
		"UNSET and a key":  "UNSET\n" + EncodePublicKey(next) + "\n",
		"no key line":      "# only comments\n",
		"not base64 first": "not base64!\n" + EncodePublicKey(next) + "\n",
	}
	for name, data := range bad {
		if keys, err := ParseKeyFile([]byte(data)); err == nil || errors.Is(err, ErrKeyUnset) {
			t.Errorf("%s: ParseKeyFile = %v, %v; want an error", name, keys, err)
		}
	}
}

// A manifest is good when either release key signed it, the current or
// the next one, and only then.
func TestVerifyAny(t *testing.T) {
	currentPub, current, _ := ed25519.GenerateKey(nil)
	nextPub, next, _ := ed25519.GenerateKey(nil)
	_, foreign, _ := ed25519.GenerateKey(nil)
	keys := []ed25519.PublicKey{currentPub, nextPub}
	msg := []byte(`{"schema":1}` + "\n")
	if err := VerifyAny(keys, msg, Sign(current, msg)); err != nil {
		t.Errorf("signed with the current key: %v", err)
	}
	if err := VerifyAny(keys, msg, Sign(next, msg)); err != nil {
		t.Errorf("signed with the next key: %v", err)
	}
	if err := VerifyAny(keys, msg, Sign(foreign, msg)); !errors.Is(err, ErrBadSignature) {
		t.Errorf("signed with a foreign key: %v", err)
	}
	if err := VerifyAny(keys, append(msg, ' '), Sign(next, msg)); !errors.Is(err, ErrBadSignature) {
		t.Errorf("changed after the next key signed it: %v", err)
	}
	if err := VerifyAny(nil, msg, Sign(current, msg)); !errors.Is(err, ErrBadSignature) {
		t.Errorf("no keys: %v", err)
	}
	if err := VerifyAny([]ed25519.PublicKey{currentPub[:8]}, msg, Sign(current, msg)); !errors.Is(err, ErrBadSignature) {
		t.Errorf("a cut key: %v", err)
	}
}

// RFC 8032 §7.1, test 2: the key, message and signature the installer uses
// to test whether OpenSSL can verify Ed25519.
func TestRFC8032Vector(t *testing.T) {
	pub, err := ParsePublicKey("PUAXw+hDiVqStwqnTRt+vJyYLM8uxJaMwM1V8Sr0Zgw=")
	if err != nil {
		t.Fatal(err)
	}
	sig := "kqAJqfDUyrhyDoILX2QlQKKye1QWUD+Ps3YiI+vbadoIWsHkPhWZbkWPNhPQ8R2MOHsurrQwKu6wDSkWErsMAA==\n"
	if err := Verify(pub, []byte{0x72}, []byte(sig)); err != nil {
		t.Fatal(err)
	}
}

func TestSignVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	msg := []byte(`{"schema":1}` + "\n")
	sig := Sign(priv, msg)
	if !strings.HasSuffix(string(sig), "\n") || len(strings.TrimSpace(string(sig))) != 88 {
		t.Fatalf("signature file %q", sig)
	}
	if err := Verify(pub, msg, sig); err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, append([]byte(" "), msg...), sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("changed manifest: %v", err)
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if err := Verify(other, msg, sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("other key: %v", err)
	}
	if err := Verify(pub, msg, []byte(base64.StdEncoding.EncodeToString([]byte("short")))); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("short signature: %v", err)
	}
}

func TestParse(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	good := `{"schema":1,"channel":"stable","version":"1.2.0","platforms":{"linux-amd64":{"url":"releases/1.2.0/koecode-linux-amd64","size":10,"sha256":"` + sum + `"}},"extra":true}`
	m, err := Parse([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.2.0" || m.Platforms["linux-amd64"].Size != 10 {
		t.Fatalf("%+v", m)
	}
	for name, data := range map[string]string{
		"channel":   strings.Replace(good, "stable", "beta", 1),
		"json":      `{"schema":1,`,
		"schema":    `{"schema":2,"channel":"stable","version":"1"}`,
		"version":   `{"schema":1,"channel":"stable"}`,
		"sha256":    `{"schema":1,"channel":"stable","version":"1","platforms":{"linux-amd64":{"url":"x","size":1,"sha256":"AB"}}}`,
		"size":      `{"schema":1,"channel":"stable","version":"1","platforms":{"linux-amd64":{"url":"x","size":0,"sha256":"` + sum + `"}}}`,
		"no url":    `{"schema":1,"channel":"stable","version":"1","platforms":{"linux-amd64":{"size":1,"sha256":"` + sum + `"}}}`,
		"uppercase": `{"schema":1,"channel":"stable","version":"1","platforms":{"linux-amd64":{"url":"x","size":1,"sha256":"` + strings.ToUpper(sum) + `"}}}`,
	} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
