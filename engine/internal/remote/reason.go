// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package remote is the engine's remote access through Tailcat: the user's
// setting, the tunnel's life (off, starting, running, failed) and what it
// tells the clients (remote.status, remote.changed).
package remote

import (
	"errors"

	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// ErrTunnelStopped means a running listener stopped serving before the
// service took it down. Retry it like a failed start.
var ErrTunnelStopped = errors.New("remote: the tunnel stopped serving")

// FailureReason is why the tunnel failed, for RemoteStatus.reason and
// remote.changed.reason. It never carries the address nor any key: err's
// message must not either.
func FailureReason(err error) koewire.Text {
	var mapErr *tailcatnet.MapError
	switch {
	case errors.As(err, &mapErr):
		return texts.RemoteRelayMapUnavailable(mapErr.URL)
	case errors.Is(err, tailcatnet.ErrBadKeys):
		return texts.RemoteKeysUnreadable()
	case errors.Is(err, tailcatnet.ErrNoRelay):
		return texts.RemoteRelayUnreachable()
	case err == nil:
		return texts.RemoteStartFailed("unknown error")
	default:
		return texts.RemoteStartFailed(err.Error())
	}
}

// RetryReason is the reason of the starting state while the engine waits to
// try again after err.
func RetryReason(err error) koewire.Text { return texts.RemoteRetrying(FailureReason(err)) }

// AwaitingIdentityReason is the reason of the starting state while the Mac
// app's own engine (serve --embedded) waits for the app's identity.
func AwaitingIdentityReason() koewire.Text { return texts.RemoteAwaitingIdentity() }

// NoRelayReason explains why the tunnel stays off with relay kind none.
func NoRelayReason() koewire.Text { return texts.RemoteNoRelay() }

// WaitingForDeviceReason is the reason of the off state while remote
// access, on by default, waits for a device to pair.
func WaitingForDeviceReason() koewire.Text { return texts.RemoteWaitingForDevice() }

// Retryable reports whether the engine tries again on its own after err:
// every failure but unreadable keys, which only a rotation mends.
func Retryable(err error) bool { return !errors.Is(err, tailcatnet.ErrBadKeys) }
