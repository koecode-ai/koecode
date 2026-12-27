// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"koecode.ai/engine/internal/release"
)

// cmdKeygen makes the production key pair (docs/release.md): release.key,
// the private key in PKCS#8 PEM (0600, in a 0700 folder), and release.pub,
// the public key in base64, one of the two lines of
// packaging/keys/release.pub: it runs once for the current key and once,
// into another folder, for the next key, kept offline. The folder must
// be outside any git work tree and must not hold a key already. Only the
// public key is printed. macOS's /usr/bin/openssl (LibreSSL) cannot make
// Ed25519 keys; OpenSSL 3 can (`openssl genpkey -algorithm ed25519`) and
// its PEM is read the same way.
func cmdKeygen(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("out", "", "folder for release.key and release.pub, outside any repository (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("keygen: -out is required")
	}
	kp, err := release.GenerateKeyPair(*dir, "release", false)
	if err != nil {
		return fmt.Errorf("keygen: %w", err)
	}
	fmt.Fprintf(stdout, "private key: %s (secret %s; never in a repository)\npublic key:  %s\n%s\n", kp.KeyFile, KeyEnv, kp.PubFile, release.EncodePublicKey(kp.Public))
	return nil
}
