// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package cpace

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

// pair runs the public API end to end: the client's and the engine's PIN
// and views of the certificates.
func pair(t *testing.T, cPIN, ePIN string, cServer, cClient, eServer, eClient []byte) (aErr, bErr error) {
	t.Helper()
	a, err := NewInitiator(cPIN, cServer, cClient, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.SID()) != SIDSize || len(a.Share()) != ShareSize {
		t.Fatalf("sid %d bytes, share %d bytes", len(a.SID()), len(a.Share()))
	}
	b, err := NewResponder(ePIN, eServer, eClient, a.SID(), a.Share(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ta, err := a.Confirm(b.Share())
	if err != nil {
		t.Fatal(err)
	}
	if len(ta) != ConfirmationSize {
		t.Fatalf("Ta is %d bytes", len(ta))
	}
	tb, bErr := b.Verify(ta)
	if bErr != nil {
		return nil, bErr
	}
	return a.Verify(tb), nil
}

func TestExchange(t *testing.T) {
	engine, device, proxy := []byte("engine cert"), []byte("device cert"), []byte("proxy cert")
	if aErr, bErr := pair(t, "123456", "123456", engine, device, engine, device); aErr != nil || bErr != nil {
		t.Fatalf("ok: client %v, engine %v", aErr, bErr)
	}
	for name, c := range map[string][6]any{
		"wrong pin":          {"123456", "123450", engine, device, engine, device},
		"other server cert":  {"123456", "123456", proxy, device, engine, device},
		"other client cert":  {"123456", "123456", engine, device, engine, proxy},
		"swapped cert roles": {"123456", "123456", device, engine, engine, device},
	} {
		_, bErr := pair(t, c[0].(string), c[1].(string), c[2].([]byte), c[3].([]byte), c[4].([]byte), c[5].([]byte))
		if bErr != ErrConfirmation {
			t.Errorf("%s: engine %v, want ErrConfirmation", name, bErr)
		}
	}
}

// TestEngineAsAttackerTb: a machine that plays the engine with a guessed PIN
// sends a Tb the client rejects.
func TestEngineAsAttackerTb(t *testing.T) {
	engine, device := []byte("engine cert"), []byte("device cert")
	a, err := NewInitiator("123456", engine, device, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake, err := NewResponder("000000", engine, device, a.SID(), a.Share(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Confirm(fake.Share()); err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(fake.own); err != ErrConfirmation {
		t.Fatalf("client accepts a Tb made with another PIN: %v", err)
	}
}

func TestSingleUse(t *testing.T) {
	engine, device := []byte("e"), []byte("d")
	a, _ := NewInitiator("123456", engine, device, nil)
	b, _ := NewResponder("123456", engine, device, a.SID(), a.Share(), nil)
	ta, _ := a.Confirm(b.Share())
	if _, err := a.Confirm(b.Share()); err != ErrUsed {
		t.Errorf("second Confirm: %v", err)
	}
	if _, err := b.Verify(make([]byte, ConfirmationSize)); err != ErrConfirmation {
		t.Errorf("wrong Ta: %v", err)
	}
	if _, err := b.Verify(ta); err != ErrUsed {
		t.Errorf("Verify after a failure: %v, want ErrUsed (one guess per exchange)", err)
	}
	if err := a.Verify(nil); err != ErrConfirmation {
		t.Errorf("client Verify(nil): %v", err)
	}
	if err := a.Verify(nil); err != ErrUsed {
		t.Errorf("second client Verify: %v", err)
	}
}

func TestResponderRejectsBadMessages(t *testing.T) {
	a, _ := NewInitiator("123456", []byte("e"), []byte("d"), nil)
	if _, err := NewResponder("123456", nil, nil, a.SID()[:15], a.Share(), nil); err != ErrInvalidSID {
		t.Errorf("short sid: %v", err)
	}
	if _, err := NewResponder("123456", nil, nil, a.SID(), a.Share()[:31], nil); err != ErrInvalidShare {
		t.Errorf("short share: %v", err)
	}
	if _, err := a.Confirm(make([]byte, ShareSize)); err != ErrInvalidShare {
		t.Errorf("client accepts a zero Yb: %v", err)
	}
}

// TestSharesDifferPerRun: the same PIN and certificates give fresh shares.
func TestSharesDifferPerRun(t *testing.T) {
	a1, _ := NewInitiator("123456", []byte("e"), []byte("d"), nil)
	a2, _ := NewInitiator("123456", []byte("e"), []byte("d"), nil)
	if bytes.Equal(a1.Share(), a2.Share()) || bytes.Equal(a1.SID(), a2.SID()) {
		t.Fatal("two runs share sid or Ya")
	}
}

// TestFormattingKeepsSecrets: %v, %+v and %#v of a party show no secret.
func TestFormattingKeepsSecrets(t *testing.T) {
	a, _ := NewInitiator("123456", []byte("e"), []byte("d"), nil)
	b, _ := NewResponder("123456", []byte("e"), []byte("d"), a.SID(), a.Share(), nil)
	secrets := []string{"123456", hex.EncodeToString(a.y), hex.EncodeToString(a.g),
		hex.EncodeToString(b.y), hex.EncodeToString(b.k), hex.EncodeToString(b.isk), hex.EncodeToString(b.macKey)}
	for _, v := range []any{a, b, *a, *b} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x", "%X", "%d", "%q"} {
			out := fmt.Sprintf(verb, v)
			for _, s := range secrets {
				if strings.Contains(out, s) {
					t.Errorf("%s of %T shows a secret: %s", verb, v, out)
				}
			}
		}
	}
}
