// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package keys embeds the public key file of packaging/keys, so every
// reader uses the one copy in the repository: release.pub (format:
// packaging/manifest.md), read by the installer and the updater.
package keys

import _ "embed"

// ReleasePub is the content of release.pub: comments and the production
// Ed25519 public key in base64, or UNSET.
//
//go:embed release.pub
var ReleasePub []byte
