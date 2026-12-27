// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && !cgo

package platform

// Without cgo the engine cannot read the audit token nor check signatures:
// every local client is a plain cli.
func peerAuditToken(int) (AuditToken, bool) { return AuditToken{}, false }

// CodeSigningRole is always RoleCLI in a build without cgo.
func CodeSigningRole(PeerCred) PeerRole { return RoleCLI }
