// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"crypto/ed25519"
	"errors"

	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/packaging/keys"
)

// testKeyValue is replaced by key_testkey.go in binaries built with the
// build tag koecode_testkey: it returns the test key stamped into them with
// -ldflags "-X koecode.ai/engine/internal/updater.testKey=<base64>". A
// release binary is built without the tag, so it has no testKey to stamp
// and only ever trusts the production key.
var testKeyValue = func() string { return "" }

// EmbeddedKeys are the public keys this binary trusts for manifests: the
// test key of a binary built for tests, else the two production keys of
// packaging/keys/release.pub, the current one and the next one (a manifest
// signed by either is good). Nothing at run time (flag, environment,
// configuration) can change them. ErrNotConfigured while the production
// key file is UNSET.
func EmbeddedKeys() ([]ed25519.PublicKey, error) {
	if v := testKeyValue(); v != "" {
		pub, err := release.ParsePublicKey(v)
		if err != nil {
			return nil, err
		}
		return []ed25519.PublicKey{pub}, nil
	}
	return keysOf(keys.ReleasePub)
}

// keysOf reads a release key file as EmbeddedKeys does.
func keysOf(file []byte) ([]ed25519.PublicKey, error) {
	pubs, err := release.ParseKeyFile(file)
	if errors.Is(err, release.ErrKeyUnset) {
		return nil, &Error{Kind: ErrNotConfigured, Err: err}
	}
	return pubs, err
}
