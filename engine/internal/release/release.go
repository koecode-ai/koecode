// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package release is the release manifest and its Ed25519 signature, as
// packaging/manifest.md defines them: the types, the release key file, and
// signing and verifying the exact bytes of a manifest. The installer reads
// the same format in shell; the updater and the release tooling use this.
package release

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Schema is the manifest format version this package knows.
const Schema = 1

// Channel is the only release channel: its manifest is <Channel>.json and
// declares it.
const Channel = "stable"

// Platforms are the manifest's platform keys, <goos>-<goarch>.
var Platforms = []string{"linux-amd64", "linux-arm64", "darwin-arm64", "darwin-amd64", "windows-amd64", "windows-arm64"}

// Manifest is stable.json.
type Manifest struct {
	Schema    int                 `json:"schema"`
	Channel   string              `json:"channel"`
	Version   string              `json:"version"`
	Published string              `json:"published,omitempty"`
	Platforms map[string]Artifact `json:"platforms"`
}

// Artifact is one platform's binary.
type Artifact struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// KeyUnset is the release key file's value before the production key pair
// exists.
const KeyUnset = "UNSET"

var (
	// ErrKeyUnset is returned for a key file that says UNSET.
	ErrKeyUnset = errors.New("release: the release key is not set")
	// ErrBadSignature is returned when a signature does not verify.
	ErrBadSignature = errors.New("release: the manifest signature is not valid")
)

// ParsePublicKey decodes a public key in the manifest's form: the 32 raw
// bytes in standard base64.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("release: public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("release: public key: %d bytes, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// EncodePublicKey is the inverse of ParsePublicKey.
func EncodePublicKey(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

// KeyFileKeys is how many keys a key file (packaging/keys/release.pub)
// holds once set: the current key, the one releases are signed with, and
// the next key, whose private half is kept offline. A binary trusts both,
// so a lost or stolen current key is dropped by a release signed with the
// next one, without reinstalling anything (docs/release.md §11).
const KeyFileKeys = 2

// KeyFileLines returns the key lines of a key file
// (packaging/keys/release.pub): the lines that are neither empty nor #
// comments, trimmed, in order.
func KeyFileLines(data []byte) []string {
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return lines
}

// ParseKeyFile reads a key file: ErrKeyUnset when its only key line says
// UNSET, else exactly KeyFileKeys different keys, one per line, the
// current key first and then the next one.
func ParseKeyFile(data []byte) ([]ed25519.PublicKey, error) {
	lines := KeyFileLines(data)
	if len(lines) == 1 && lines[0] == KeyUnset {
		return nil, ErrKeyUnset
	}
	if len(lines) != KeyFileKeys {
		return nil, fmt.Errorf("release: key file: %d keys, want %d (the current key and the next one) or UNSET", len(lines), KeyFileKeys)
	}
	keys := make([]ed25519.PublicKey, 0, len(lines))
	for i, line := range lines {
		pub, err := ParsePublicKey(line)
		if err != nil {
			return nil, fmt.Errorf("release: key file, key %d: %w", i+1, err)
		}
		for _, k := range keys {
			if k.Equal(pub) {
				return nil, errors.New("release: key file: the current and the next key are the same key")
			}
		}
		keys = append(keys, pub)
	}
	return keys, nil
}

// Sign returns the content of stable.json.sig for manifest: the
// signature of its exact bytes, base64, with a newline.
func Sign(priv ed25519.PrivateKey, manifest []byte) []byte {
	sig := ed25519.Sign(priv, manifest)
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n")
}

// Verify checks sigFile (the content of stable.json.sig) against the
// exact bytes of manifest.
func Verify(pub ed25519.PublicKey, manifest, sigFile []byte) error {
	sig, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(sigFile)))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrBadSignature
	}
	if !ed25519.Verify(pub, manifest, sig) {
		return ErrBadSignature
	}
	return nil
}

// VerifyAny checks sigFile against manifest with each of keys, and passes
// when one of them signed it: a binary trusts the current and the next
// release key alike.
func VerifyAny(keys []ed25519.PublicKey, manifest, sigFile []byte) error {
	for _, pub := range keys {
		if len(pub) != ed25519.PublicKeySize {
			continue
		}
		if Verify(pub, manifest, sigFile) == nil {
			return nil
		}
	}
	return ErrBadSignature
}

// Parse decodes a manifest and checks what every reader must: the schema,
// that it declares Channel, and that each artifact is well formed. It does
// not check the signature: call Verify on the same bytes first.
func Parse(data []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("release: manifest: %w", err)
	}
	if m.Schema < 1 || m.Schema > Schema {
		return nil, fmt.Errorf("release: manifest schema %d not supported (want 1 to %d)", m.Schema, Schema)
	}
	if m.Channel != Channel {
		return nil, fmt.Errorf("%w: %q, want %q", ErrWrongChannel, m.Channel, Channel)
	}
	if m.Version == "" {
		return nil, errors.New("release: manifest has no version")
	}
	for key, a := range m.Platforms {
		if err := a.check(); err != nil {
			return nil, fmt.Errorf("release: manifest platform %s: %w", key, err)
		}
	}
	return &m, nil
}

func (a Artifact) check() error {
	if a.URL == "" {
		return errors.New("no url")
	}
	if err := checkURL(a.URL); err != nil {
		return err
	}
	if a.Size <= 0 {
		return errors.New("no size")
	}
	if len(a.SHA256) != 64 || strings.ToLower(a.SHA256) != a.SHA256 {
		return errors.New("sha256 is not 64 lowercase hex digits")
	}
	if _, err := hex.DecodeString(a.SHA256); err != nil {
		return errors.New("sha256 is not 64 lowercase hex digits")
	}
	return nil
}
