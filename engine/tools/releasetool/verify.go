// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"koecode.ai/engine/internal/release"
)

// VerifyOptions checks a staged site before anything is uploaded.
type VerifyOptions struct {
	Site string
	// Keys are the keys the binaries just built trust, and a manifest must
	// verify with one of them: the two of packaging/keys/release.pub for a
	// release (the current key and the next one), the test key for a test
	// build.
	Keys []ed25519.PublicKey
	// Version, when set, is the version the manifest must announce.
	Version string
	// Binaries checks that every binary of the site carries every one of
	// Keys, so a manifest signed with another key than the binaries trust,
	// or binaries built with another key file, are refused before they
	// leave the machine.
	Binaries bool
}

// Verified says what Verify checked.
type Verified struct {
	Files []string // site-relative binaries, checked against the manifest
}

// Verify checks the site's stable.json with the code the engine
// uses (internal/release): the signature over its exact bytes with one of
// Keys, its schema and channel, and that each platform's binary is in the
// site with the manifest's size and SHA-256.
func Verify(o VerifyOptions) (*Verified, error) {
	if len(o.Keys) == 0 {
		return nil, errors.New("verify: no public key")
	}
	encoded := make([]string, len(o.Keys))
	for i, k := range o.Keys {
		if len(k) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("verify: public key %d has %d bytes, want %d", i+1, len(k), ed25519.PublicKeySize)
		}
		encoded[i] = release.EncodePublicKey(k)
	}
	files := map[string]bool{}
	mpath := filepath.Join(o.Site, manifestFile)
	body, err := os.ReadFile(mpath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("verify: no manifest in %s", o.Site)
	}
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(mpath + ".sig")
	if err != nil {
		return nil, fmt.Errorf("verify: %s has no signature: %w", manifestFile, err)
	}
	if err := release.VerifyAny(o.Keys, body, sig); err != nil {
		return nil, fmt.Errorf("verify: %s does not verify with the public keys %s embedded in the binaries (is the signing key the right one?): %w", manifestFile, strings.Join(encoded, ", "), err)
	}
	m, err := release.Parse(body)
	if err != nil {
		return nil, fmt.Errorf("verify: %w", err)
	}
	if o.Version != "" && m.Version != o.Version {
		return nil, fmt.Errorf("verify: %s announces %q, want %q", manifestFile, m.Version, o.Version)
	}
	if len(m.Platforms) == 0 {
		return nil, fmt.Errorf("verify: %s has no platform", manifestFile)
	}
	for _, p := range sortedKeys(m.Platforms) {
		a := m.Platforms[p]
		rel, err := siteRelative(a.URL)
		if err != nil {
			return nil, fmt.Errorf("verify: %s, %s: %w", manifestFile, p, err)
		}
		data, err := os.ReadFile(filepath.Join(o.Site, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("verify: %s, %s: %w", manifestFile, p, err)
		}
		if int64(len(data)) != a.Size {
			return nil, fmt.Errorf("verify: %s, %s: %s has %d bytes, the manifest says %d", manifestFile, p, rel, len(data), a.Size)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != a.SHA256 {
			return nil, fmt.Errorf("verify: %s, %s: the SHA-256 of %s is not the manifest's", manifestFile, p, rel)
		}
		if o.Binaries && !files[rel] {
			for _, k := range encoded {
				if !bytes.Contains(data, []byte(k)) {
					return nil, fmt.Errorf("verify: %s does not carry the public key %s: it was built with another key file, and would refuse the manifests signed with that key", rel, k)
				}
			}
		}
		files[rel] = true
	}
	return &Verified{Files: sortedKeys(files)}, nil
}

// siteRelative checks a manifest URL with the manifest's rule for relative
// URLs and returns it: a staged site only uses relative URLs.
func siteRelative(u string) (string, error) {
	if err := release.CheckRelativeURL(u); err != nil {
		return "", fmt.Errorf("%w; a staged release uses plain relative urls", err)
	}
	return path.Clean(u), nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func cmdVerify(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	site := fs.String("site", "", "staged site folder (required)")
	pub := fs.String("pub", "", "public key, base64")
	pubFile := fs.String("pub-file", "", "key file in the form of packaging/keys/release.pub (the current and the next key)")
	version := fs.String("version", "", "version the manifest must announce")
	binaries := fs.Bool("binaries", false, "also check that every binary carries the public key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *site == "" {
		return errors.New("verify: -site is required")
	}
	if (*pub == "") == (*pubFile == "") {
		return errors.New("verify: give one of -pub and -pub-file")
	}
	var keys []ed25519.PublicKey
	var err error
	if *pub != "" {
		var key ed25519.PublicKey
		if key, err = release.ParsePublicKey(*pub); err == nil {
			keys = []ed25519.PublicKey{key}
		}
	} else {
		var data []byte
		if data, err = os.ReadFile(*pubFile); err == nil {
			keys, err = release.ParseKeyFile(data)
			if errors.Is(err, release.ErrKeyUnset) {
				err = fmt.Errorf("%s says UNSET: generate the production key pair first (docs/release.md)", *pubFile)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	v, err := Verify(VerifyOptions{Site: *site, Keys: keys, Version: *version, Binaries: *binaries})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "ok %s\n", manifestFile)
	for _, f := range v.Files {
		fmt.Fprintf(stdout, "ok %s\n", f)
	}
	return nil
}
