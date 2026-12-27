// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix && !darwin && !linux

package platform

import "errors"

func peerCred(int) (PeerCred, error) {
	return PeerCred{}, errors.New("platform: peer credentials are only implemented on macOS and Linux")
}
