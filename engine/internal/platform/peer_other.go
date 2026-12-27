// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux

package platform

func processCgroup(int) string { return "" }

// CodeSigningRole is always RoleCLI here.
func CodeSigningRole(PeerCred) PeerRole { return RoleCLI }
