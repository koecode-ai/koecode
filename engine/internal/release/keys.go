// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package release

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/platform"
)

// ErrKeyExists is returned by GenerateKeyPair when, without replace, the
// folder already holds one of the two files.
var ErrKeyExists = errors.New("a key pair is never replaced by accident")

// LoadPrivateKey decodes a signing key: an Ed25519 private key in PKCS#8
// PEM, what GenerateKeyPair and `openssl genpkey -algorithm ed25519` write.
// source names the key (a file, a variable) in the errors, which never
// carry the content.
func LoadPrivateKey(data []byte, source string) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("signing key %s: no PEM block (want an Ed25519 private key in PKCS#8 PEM)", source)
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("signing key %s: not a PKCS#8 private key (want an Ed25519 private key in PKCS#8 PEM)", source)
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("signing key %s: not an Ed25519 key", source)
	}
	return priv, nil
}

// KeyPair is what GenerateKeyPair wrote.
type KeyPair struct {
	Dir     string // absolute
	KeyFile string // <dir>/<name>.key
	PubFile string // <dir>/<name>.pub
	Public  ed25519.PublicKey
}

// GenerateKeyPair makes a new Ed25519 key pair in dir: <name>.key, the
// private key in PKCS#8 PEM (0600, in a folder made 0700), and <name>.pub,
// the public key in the manifest's base64 form with a newline. dir must be
// outside any git work tree. Without replace, an existing <name>.key or
// <name>.pub is ErrKeyExists.
func GenerateKeyPair(dir, name string, replace bool) (*KeyPair, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if repo := gitWorkTree(abs); repo != "" {
		return nil, fmt.Errorf("%s is inside the git work tree %s: the private key never goes in a repository", abs, repo)
	}
	kp := &KeyPair{Dir: abs, KeyFile: filepath.Join(abs, name+".key"), PubFile: filepath.Join(abs, name+".pub")}
	for _, p := range []string{kp.KeyFile, kp.PubFile} {
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		if !replace {
			return nil, fmt.Errorf("%s exists; %w", p, ErrKeyExists)
		}
		if err := os.Remove(p); err != nil {
			return nil, err
		}
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(kp.KeyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if err := pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	// Mode 0600 protects nothing on Windows: the key gets a DACL of the
	// user's alone.
	if err := platform.Secure(kp.KeyFile); err != nil {
		return nil, err
	}
	if err := os.WriteFile(kp.PubFile, []byte(EncodePublicKey(pub)+"\n"), 0o644); err != nil { //nolint:gosec // G306: the public key is published
		return nil, err
	}
	kp.Public = pub
	return kp, nil
}

// gitWorkTree returns the closest parent of path (itself included) that
// holds a .git entry, or "".
func gitWorkTree(path string) string {
	for p := path; ; {
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return ""
		}
		p = parent
	}
}
