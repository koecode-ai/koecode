// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pairing

import (
	"errors"
	"fmt"
	"sync"

	"koecode.ai/engine/internal/cpace"
)

// PINExchange is a device starting to pair by PIN (pairing.pin_exchange):
// CPace's first message and what the device tells about itself. Nothing in
// it is secret.
type PINExchange struct {
	// SID and Share are the client's session id and share Ya.
	SID, Share []byte
	DeviceName string
	// ServerCertificateDER is the certificate the engine served in this
	// connection's TLS (not the identity's now), and CertificateDER the
	// client's: CPace's CI binds both.
	ServerCertificateDER, CertificateDER []byte
	// Remote is the client's address (host or host:port), counted for the
	// per-address limit.
	Remote string
	// Client is the connection's id, for the log.
	Client string
}

// PINAttempt is a PIN exchange the engine answered: it was counted as a
// failed attempt of its window before anything was computed with the PIN,
// and only a matching confirmation (Confirm) turns it into a pairing. Each
// attempt admits a single confirmation; Abandon settles it as failed (the
// connection closed, a message out of order). It holds the exchange's
// secrets until then: never log it.
type PINAttempt struct {
	p      *Pairing
	w      *pairingWindow
	req    PINExchange
	ip     string
	share  []byte
	mu     sync.Mutex
	resp   *cpace.Responder
	closed bool
}

// StartPIN answers pairing.pin_exchange against the open window. What does
// not depend on the PIN is checked first and counts nothing
// (ErrNoCertificate, ErrInvalidExchange); then the window must be open
// (ErrClosed) and the address not blocked (ErrTooManyAttempts), and the
// attempt is counted in the window's failures and the address's before the
// PIN is used: a window never starts more than MaxFailures exchanges, nor
// more than MaxFailuresPerIP from one address (ErrTooManyAttempts once
// they are all pending). The caller keeps the attempt with its connection
// and settles it with Confirm or Abandon.
func (p *Pairing) StartPIN(req PINExchange) (*PINAttempt, error) {
	if len(req.CertificateDER) == 0 || len(req.ServerCertificateDER) == 0 {
		return nil, ErrNoCertificate
	}
	if len(req.SID) != cpace.SIDSize || cpace.CheckShare(req.Share) != nil {
		return nil, ErrInvalidExchange
	}
	ip := RemoteIP(req.Remote)

	p.mu.Lock()
	w, err := p.admitLocked(req.Client, ip)
	if err != nil {
		p.unlock()
		return nil, err
	}
	if w.failures >= p.cfg.MaxFailures {
		// Every attempt of the window is pending: the window closes when
		// one of them fails.
		p.unlock()
		p.log.Warn("pairing attempt while all of the window's are pending", "client", req.Client, "remote", ip)
		return nil, ErrTooManyAttempts
	}
	if w.PIN == "" {
		// A window opened without a TCP port has no PIN to pair with.
		p.unlock()
		return nil, ErrClosed
	}
	w.failures++
	w.perIP[ip]++
	pin, started := w.PIN, w.failures
	p.unlock()
	p.log.Info("pairing PIN exchange started", "client", req.Client, "remote", ip, "attempt", started)

	a := &PINAttempt{p: p, w: w, req: req, ip: ip}
	resp, err := cpace.NewResponder(pin, req.ServerCertificateDER, req.CertificateDER, req.SID, req.Share, nil)
	if err != nil {
		// Only the system's randomness fails here: the shares were checked.
		a.Abandon()
		p.log.Error("cannot answer the PIN exchange", "client", req.Client, "err", err)
		if errors.Is(err, cpace.ErrInvalidShare) || errors.Is(err, cpace.ErrInvalidSID) {
			return nil, ErrInvalidExchange
		}
		return nil, fmt.Errorf("pairing: PIN exchange: %w", err)
	}
	a.resp, a.share = resp, resp.Share()
	return a, nil
}

// Format keeps the attempt out of logs whatever the verb: it holds the
// exchange's secrets.
func (a *PINAttempt) Format(f fmt.State, _ rune) { _, _ = fmt.Fprint(f, "pairing.PINAttempt") }

// Share is the engine's share Yb, the result of pairing.pin_exchange.
func (a *PINAttempt) Share() []byte { return a.share }

// Confirm settles the attempt with the client's confirmation Ta
// (pairing.pin_confirm). When it matches, the device is stored with the
// connection's certificate, the window closes, OnPaired runs and Confirm
// returns the engine's Tb with the pairing. Otherwise the attempt stays a
// failure, which closes the window when it was its last one:
// ErrWrongPIN for a Ta that does not match (a wrong PIN or someone in the
// middle), ErrClosed when the window expired, closed or was replaced since
// StartPIN, ErrNoExchange when the attempt was already settled. ErrStore
// leaves the attempt counted and the window open, unless it was the
// window's last attempt.
func (a *PINAttempt) Confirm(ta []byte) (Paired, []byte, error) {
	a.mu.Lock()
	resp := a.resp
	if a.closed || resp == nil {
		a.mu.Unlock()
		return Paired{}, nil, ErrNoExchange
	}
	a.closed, a.resp = true, nil
	a.mu.Unlock()

	p := a.p
	p.mu.Lock()
	if p.openLocked() != a.w {
		p.unlock()
		_, _ = resp.Verify(nil) // drops the secrets
		p.log.Info("PIN confirmation after its window closed", "client", a.req.Client, "remote", a.ip)
		return Paired{}, nil, ErrClosed
	}
	tb, err := resp.Verify(ta)
	if err != nil {
		closed := p.closeIfSpentLocked(a.w)
		failures := a.w.failures
		p.unlock()
		p.log.Warn("pairing failed", "client", a.req.Client, "remote", a.ip, "by_token", false, "failures", failures, "window_closed", closed)
		return Paired{}, nil, ErrWrongPIN
	}
	paired, err := p.pairLocked(Claim{DeviceName: a.req.DeviceName, CertificateDER: a.req.CertificateDER, Remote: a.req.Remote, Client: a.req.Client}, a.w, a.ip, false)
	if err != nil {
		return Paired{}, nil, err
	}
	return paired, tb, nil
}

// Abandon settles a pending attempt as failed: its connection closed or
// sent a message out of order. It closes the window when that was its last
// attempt. Abandoning a settled attempt does nothing.
func (a *PINAttempt) Abandon() {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	resp := a.resp
	a.closed, a.resp = true, nil
	a.mu.Unlock()
	if resp != nil {
		_, _ = resp.Verify(nil) // drops the secrets
	}

	p := a.p
	p.mu.Lock()
	closed := p.closeIfSpentLocked(a.w)
	failures := a.w.failures
	p.unlock()
	p.log.Warn("pairing PIN exchange abandoned", "client", a.req.Client, "remote", a.ip, "failures", failures, "window_closed", closed)
}
