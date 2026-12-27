// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package cpace

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
)

// KoeCode's parameters of the PIN exchange (docs/protocol.md «Pairing»).
const (
	// Protocol is the label in front of CI; it changes if the exchange does.
	Protocol = "koecode-p4-pin/1"
	// SIDSize is the session id the client draws (pairing.pin_exchange.sid).
	SIDSize = 16
	// ShareSize is a share Ya or Yb (pairing.pin_exchange.share).
	ShareSize = fieldSize
	// ConfirmationSize is a tag Ta or Tb (pairing.pin_confirm.confirmation).
	ConfirmationSize = sha512.Size
)

// Errors of the exchange. None says anything about the PIN except
// ErrConfirmation, which is what a wrong PIN or a machine in the middle gives.
var (
	// ErrInvalidSID is a session id that is not SIDSize bytes.
	ErrInvalidSID = errors.New("cpace: invalid session id")
	// ErrConfirmation is a tag that does not match: wrong PIN, other
	// certificates (a machine in the middle) or a tampered message.
	ErrConfirmation = errors.New("cpace: confirmation does not match")
	// ErrUsed is a second use of a party that already confirmed or failed.
	ErrUsed = errors.New("cpace: exchange already used")
)

// ChannelID is KoeCode's CI: lv_cat(Protocol, SHA-256(server certificate),
// SHA-256(client certificate)), with the DER leaf certificates as each side
// sees them in its TLS connection.
func ChannelID(serverCert, clientCert []byte) []byte {
	s := sha256.Sum256(serverCert)
	c := sha256.Sum256(clientCert)
	return lvCat([]byte(Protocol), s[:], c[:])
}

// CheckShare rejects, without the PIN, a share the responder must abort on:
// a length other than ShareSize or a low-order point. With X25519's clamped
// scalars the product is the neutral element for those whatever the scalar,
// so a fixed one tells (draft B.1.10). The engine calls it before it counts
// an attempt: a malformed share does not depend on the PIN, so it spends
// none of the window's attempts.
func CheckShare(share []byte) error {
	if len(share) != ShareSize {
		return ErrInvalidShare
	}
	probe := make([]byte, fieldSize)
	probe[0] = 1
	_, err := scalarMultVfy(probe, share)
	return err
}

// party is what both roles keep. It holds secrets: it never formats them
// (Format) and drops them once the exchange is over.
type party struct {
	sid    []byte
	ci     []byte
	g      []byte
	y      []byte // the scalar ya or yb
	share  []byte // Ya or Yb
	k      []byte
	isk    []byte
	macKey []byte
	own    []byte // the tag this party sends
	peer   []byte // the tag it expects
	used   bool
}

// derive computes K, ISK, mac_key and both tags once both shares are known.
func (p *party) derive(ya, yb, peerShare []byte) error {
	k, err := scalarMultVfy(p.y, peerShare)
	if err != nil {
		return err
	}
	p.k = k
	p.isk = computeISK(p.sid, k, ya, nil, yb, nil)
	p.macKey = computeMACKey(p.sid, p.isk)
	return nil
}

// wipe drops the secrets: the exchange admits a single guess.
func (p *party) wipe() {
	for _, b := range [][]byte{p.y, p.g, p.k, p.isk, p.macKey} {
		clear(b)
	}
	p.y, p.k, p.isk, p.macKey, p.g = nil, nil, nil, nil, nil
	p.used = true
}

// Format keeps secrets out of logs whatever the verb (%v, %+v, %#v, %x…),
// for a party and for a copy of it.
func (p party) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "cpace.party") }

// Initiator is party A, the client: it draws sid and ya, sends sid and Ya,
// receives Yb, sends Ta and checks the engine's Tb.
type Initiator struct{ party }

// NewInitiator starts the exchange for the client with the PIN the user
// typed and the certificates of its TLS connection: the server's it sees and
// its own. random is crypto/rand.Reader when nil.
func NewInitiator(pin string, serverCert, clientCert []byte, random io.Reader) (*Initiator, error) {
	if random == nil {
		random = rand.Reader
	}
	sid := make([]byte, SIDSize)
	y := make([]byte, fieldSize)
	if _, err := io.ReadFull(random, sid); err != nil {
		return nil, fmt.Errorf("cpace: session id: %w", err)
	}
	if _, err := io.ReadFull(random, y); err != nil {
		return nil, fmt.Errorf("cpace: scalar: %w", err)
	}
	return newInitiator(pin, ChannelID(serverCert, clientCert), sid, y)
}

// newInitiator is NewInitiator with a given CI, sid and scalar (vectors).
func newInitiator(pin string, ci, sid, y []byte) (*Initiator, error) {
	a := &Initiator{party{sid: sid, ci: ci, y: y}}
	a.g = calculateGenerator([]byte(pin), ci, sid)
	share, err := scalarMultVfy(y, a.g)
	if err != nil {
		return nil, err
	}
	a.share = share
	return a, nil
}

// SID is the session id to send in pairing.pin_exchange.
func (a *Initiator) SID() []byte { return a.sid }

// Share is Ya, to send in pairing.pin_exchange.
func (a *Initiator) Share() []byte { return a.share }

// Confirm takes the engine's Yb and returns Ta, to send in
// pairing.pin_confirm. ErrInvalidShare is a low-order Yb: abort.
func (a *Initiator) Confirm(shareB []byte) ([]byte, error) {
	if a.used || a.own != nil {
		return nil, ErrUsed
	}
	if len(shareB) != ShareSize {
		a.wipe()
		return nil, ErrInvalidShare
	}
	if err := a.derive(a.share, shareB, shareB); err != nil {
		a.wipe()
		return nil, err
	}
	a.own = tag(a.macKey, a.share, nil)
	a.peer = tag(a.macKey, shareB, nil)
	return a.own, nil
}

// Verify checks the engine's Tb, in constant time. Only a nil error lets the
// client trust the engine's certificate. The Initiator is single-use.
func (a *Initiator) Verify(tb []byte) error {
	if a.used || a.peer == nil {
		return ErrUsed
	}
	ok := subtle.ConstantTimeCompare(a.peer, tb) == 1
	a.wipe()
	if !ok {
		return ErrConfirmation
	}
	return nil
}

// Responder is party B, the engine: it receives sid and Ya, sends Yb,
// checks the client's Ta and only then returns Tb.
type Responder struct {
	party
	shareA []byte
}

// NewResponder answers pairing.pin_exchange with the window's PIN and the
// certificates of this connection: the one the engine served and the
// client's. It returns ErrInvalidSID or ErrInvalidShare for messages that do
// not depend on the PIN (CheckShare says the same before the attempt is
// counted). random is crypto/rand.Reader when nil.
func NewResponder(pin string, serverCert, clientCert, sid, shareA []byte, random io.Reader) (*Responder, error) {
	if len(sid) != SIDSize {
		return nil, ErrInvalidSID
	}
	if err := CheckShare(shareA); err != nil {
		return nil, err
	}
	if random == nil {
		random = rand.Reader
	}
	y := make([]byte, fieldSize)
	if _, err := io.ReadFull(random, y); err != nil {
		return nil, fmt.Errorf("cpace: scalar: %w", err)
	}
	return newResponder(pin, ChannelID(serverCert, clientCert), sid, shareA, y)
}

// newResponder is NewResponder with a given CI and scalar (vectors).
func newResponder(pin string, ci, sid, shareA, y []byte) (*Responder, error) {
	b := &Responder{party: party{sid: sid, ci: ci, y: y}, shareA: shareA}
	b.g = calculateGenerator([]byte(pin), ci, sid)
	share, err := scalarMultVfy(y, b.g)
	if err != nil {
		return nil, err
	}
	b.share = share
	if err := b.derive(shareA, share, shareA); err != nil {
		return nil, err
	}
	b.own = tag(b.macKey, share, nil)
	b.peer = tag(b.macKey, shareA, nil)
	return b, nil
}

// Share is Yb, the result of pairing.pin_exchange.
func (b *Responder) Share() []byte { return b.share }

// Verify checks the client's Ta in constant time and, when it matches,
// returns Tb for the result of pairing.pin_confirm. ErrConfirmation is a
// wrong PIN or a machine in the middle. The Responder is single-use.
func (b *Responder) Verify(ta []byte) ([]byte, error) {
	if b.used {
		return nil, ErrUsed
	}
	ok := subtle.ConstantTimeCompare(b.peer, ta) == 1
	tb := b.own
	b.wipe()
	if !ok {
		return nil, ErrConfirmation
	}
	return tb, nil
}

// Format keeps secrets out of logs whatever the verb, for the Initiator and
// for a copy of it.
func (a Initiator) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "cpace.Initiator") }

// Format keeps secrets out of logs whatever the verb, for the Responder and
// for a copy of it.
func (b Responder) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "cpace.Responder") }
