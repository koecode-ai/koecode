// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// `koecode pair` on an engine closed to the local network: while its remote
// access is still starting, or waits for a device (each pairing.open starts
// it), pairing.open answers unavailable, and the command asks again instead
// of failing.

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func TestOpenPairingWindowWaitsForAStartingTunnel(t *testing.T) {
	unavailable := &koewire.RPCError{Code: koewire.RPCErrorCodeUnavailable, Message: "no way in"}
	window := &koewire.PairingOpenResult{Link: "koecode://pair?tc=x"}

	t.Run("asks again while remote access starts", func(t *testing.T) {
		opens := 0
		open := func(context.Context) (*koewire.PairingOpenResult, error) {
			opens++
			if opens < 3 {
				return nil, unavailable
			}
			return window, nil
		}
		remote := func(context.Context) (koewire.RemoteStatus, error) {
			return koewire.RemoteStatus{State: koewire.RemoteStateStarting}, nil
		}
		var say bytes.Buffer
		w, err := openPairingWindow(t.Context(), &say, open, remote)
		if err != nil || w != window || opens != 3 {
			t.Fatalf("openPairingWindow = %v, %v after %d opens; want the window after 3", w, err, opens)
		}
		if got := strings.Count(say.String(), "Waiting for remote access"); got != 1 {
			t.Errorf("said it waits %d times, want once:\n%s", got, say.String())
		}
	})

	t.Run("asks again while remote access waits for a device", func(t *testing.T) {
		opens := 0
		open := func(context.Context) (*koewire.PairingOpenResult, error) {
			opens++
			if opens < 2 {
				return nil, unavailable
			}
			return window, nil
		}
		waiting := texts.RemoteWaitingForDevice()
		remote := func(context.Context) (koewire.RemoteStatus, error) {
			return koewire.RemoteStatus{Enabled: true, State: koewire.RemoteStateOff, Reason: &waiting}, nil
		}
		if w, err := openPairingWindow(t.Context(), &bytes.Buffer{}, open, remote); err != nil || w != window || opens != 2 {
			t.Fatalf("openPairingWindow = %v, %v after %d opens; want the window after 2", w, err, opens)
		}
	})

	t.Run("gives up when remote access is not starting", func(t *testing.T) {
		for _, state := range []koewire.RemoteState{koewire.RemoteStateOff, koewire.RemoteStateFailed, koewire.RemoteStateRunning} {
			opens := 0
			open := func(context.Context) (*koewire.PairingOpenResult, error) {
				opens++
				return nil, unavailable
			}
			remote := func(context.Context) (koewire.RemoteStatus, error) { return koewire.RemoteStatus{State: state}, nil }
			var say bytes.Buffer
			if _, err := openPairingWindow(t.Context(), &say, open, remote); !errors.Is(err, unavailable) || opens != 1 {
				t.Errorf("%s: err %v after %d opens; want the engine's answer after 1", state, err, opens)
			}
			if say.Len() != 0 {
				t.Errorf("%s: said %q", state, say.String())
			}
		}
	})

	t.Run("another error is the answer at once", func(t *testing.T) {
		other := &koewire.RPCError{Code: koewire.RPCErrorCodeInternal, Message: "broken"}
		opens := 0
		open := func(context.Context) (*koewire.PairingOpenResult, error) {
			opens++
			return nil, other
		}
		remote := func(context.Context) (koewire.RemoteStatus, error) {
			t.Error("remote.status asked after another error")
			return koewire.RemoteStatus{}, nil
		}
		if _, err := openPairingWindow(t.Context(), &bytes.Buffer{}, open, remote); !errors.Is(err, other) || opens != 1 {
			t.Errorf("err %v after %d opens", err, opens)
		}
	})

	t.Run("stops at pairTunnelWait", func(t *testing.T) {
		old := pairTunnelWait
		pairTunnelWait = 1500 * time.Millisecond
		t.Cleanup(func() { pairTunnelWait = old })
		opens := 0
		open := func(context.Context) (*koewire.PairingOpenResult, error) {
			opens++
			return nil, unavailable
		}
		remote := func(context.Context) (koewire.RemoteStatus, error) {
			return koewire.RemoteStatus{State: koewire.RemoteStateStarting}, nil
		}
		start := time.Now()
		if _, err := openPairingWindow(t.Context(), &bytes.Buffer{}, open, remote); !errors.Is(err, unavailable) {
			t.Errorf("err %v, want the engine's answer", err)
		}
		if took := time.Since(start); took > 5*time.Second || opens < 2 {
			t.Errorf("took %s and %d opens; want about pairTunnelWait and a second attempt", took, opens)
		}
	})
}
