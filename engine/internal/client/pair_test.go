// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/wire/koewire"
)

// A link without a port is dialled on the default one, never on port 0.
func TestPairLinkWithoutPortUsesTheDefault(t *testing.T) {
	cfg, err := OpenConfig(filepath.Join(t.TempDir(), "cfg"))
	if err != nil {
		t.Fatal(err)
	}
	link := pairlink.Link{Hosts: []string{"127.0.0.1"}, FP: strings.Repeat("ab", 32), Token: "token", Name: "engine"}.String()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = PairLink(ctx, cfg, link, "test", "")
	if err == nil {
		t.Fatal("paired with an engine that is not there")
	}
	// Something may answer on the default port (an engine on this machine):
	// its certificate does not match, which shows the port was right too.
	if errors.Is(err, ErrPinMismatch) {
		return
	}
	if msg := err.Error(); !strings.Contains(msg, "127.0.0.1:8765") || strings.Contains(msg, "127.0.0.1:0") {
		t.Fatalf("error %q, want a dial of 127.0.0.1:8765", msg)
	}
}

// PINExchange needs the certificates of both ends, and hands an engine's
// refusal back as a *PairingError.
func TestPINExchangeRefusals(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var methods []string
	refuse := func(_ context.Context, method string, _ map[string]any) (*koewire.RPCResult, error) {
		methods = append(methods, method)
		return &koewire.RPCResult{Error: &koewire.RPCError{Code: koewire.RPCErrorCodeInvalidCredentials, Message: "no"}}, nil
	}
	p := koewire.PairingClaimParams{DeviceName: "test"}
	if _, err := PINExchange(ctx, refuse, "123456", nil, []byte("own"), p); !errors.Is(err, ErrPinMismatch) || len(methods) != 0 {
		t.Fatalf("no engine certificate: %v (%v called)", err, methods)
	}
	shown, own := []byte("engine certificate"), []byte("client certificate")
	_, err := PINExchange(ctx, refuse, "123456", shown, own, p)
	var pe *PairingError
	if !errors.As(err, &pe) || pe.Err.Code != koewire.RPCErrorCodeInvalidCredentials || len(methods) != 1 || methods[0] != koewire.MethodPairingPinExchange {
		t.Fatalf("refused: %v (%v called)", err, methods)
	}
}
