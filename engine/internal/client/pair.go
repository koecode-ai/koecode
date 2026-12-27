// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"tailscale.com/types/key"

	"koecode.ai/engine/internal/cpace"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

// PairingError is a pairing.claim the engine refused.
type PairingError struct{ Err *koewire.RPCError }

func (e *PairingError) Error() string { return "pairing failed: " + e.Err.Message }

func (e *PairingError) Unwrap() error { return e.Err }

// dialUnauthenticated connects to the engine, not trusted yet, for
// pairing: the connection then only takes pairing.claim, the PIN exchange
// and engine.ping.
func dialUnauthenticated(ctx context.Context, o DialOptions, p koewire.PairingClaimParams) (*Conn, error) {
	ws, err := DialWS(ctx, o)
	if err != nil {
		return nil, err
	}
	return handshake(ctx, ws, Options{DeviceName: p.DeviceName, AppVersion: p.Client.AppVersion, Unauthenticated: true})
}

// refused is err as a *PairingError when the engine refused the pairing.
func refused(err error) error {
	var re *koewire.RPCError
	if errors.As(err, &re) {
		return &PairingError{Err: re}
	}
	return err
}

func claimParams(deviceName, appVersion string) koewire.PairingClaimParams {
	if deviceName == "" {
		deviceName = DefaultDeviceName()
	}
	hello := NewHello(Options{DeviceName: deviceName, AppVersion: appVersion})
	return koewire.PairingClaimParams{DeviceName: deviceName, Client: hello.Client}
}

// PairLink pairs with the engine of a koecode://pair link: the engine's
// certificate is pinned by the link's fp, and the link's one-time token
// proves the window is ours.
func PairLink(ctx context.Context, cfg *Config, rawLink, deviceName, appVersion string) (Engine, error) {
	link, err := pairlink.ParseLink(rawLink)
	if err != nil {
		return Engine{}, fmt.Errorf("bad pairing link: %w", err)
	}
	if link.Token == "" {
		return Engine{}, errors.New("the pairing link has no token")
	}
	cert, err := cfg.Identity(deviceName)
	if err != nil {
		return Engine{}, err
	}
	p := claimParams(deviceName, appVersion)
	p.Token = link.Token
	// The link's addresses (its port, or the default one), the reachable
	// first (byReach), and its Tailcat address in connectEngine's order.
	// The token goes only to the connection that reached welcome first,
	// under the TLS pinned by fp.
	var k key.NodePrivate
	if link.Tailcat != "" {
		if k, err = cfg.NodeKey(); err != nil {
			return Engine{}, err
		}
	}
	addrs := link.Addrs()
	c, err := connectEngine(ctx, addrs, link.Tailcat, k, DialOptions{Certificate: &cert, FP: link.FP, DERPMapURL: cfg.DERPMapURL},
		func(ctx context.Context, ws *WS) (*Conn, error) {
			return handshake(ctx, ws, Options{DeviceName: p.DeviceName, AppVersion: p.Client.AppVersion, Unauthenticated: true})
		})
	if err != nil {
		return Engine{}, fmt.Errorf("cannot pair: %w", err)
	}
	ok, err := Call(ctx, c, koewire.RPCPairingClaim, &p)
	via := c.Addr
	c.Close()
	if err != nil {
		return Engine{}, refused(err)
	}
	port := link.Port
	if port == 0 {
		port = pairlink.DefaultPort
	}
	// The host that answered goes first (none through Tailcat).
	var hosts []string
	for i, a := range addrs {
		if a == via {
			hosts = append(hosts, link.Hosts[i])
		}
	}
	for i, h := range link.Hosts {
		if addrs[i] != via {
			hosts = append(hosts, h)
		}
	}
	name := link.Name
	if name == "" {
		name = ok.Engine.EngineName
	}
	e := Engine{Name: name, FP: link.FP, Hosts: hosts, Port: port, DeviceID: ok.DeviceID, Tailcat: link.Tailcat}
	return finishPairing(ctx, cfg, &cert, k, e, p.DeviceName)
}

// PairPIN pairs as the iPhone does: with the PIN the engine shows, through
// pairing.pin_exchange and pairing.pin_confirm (CPace bound to the
// certificates of both ends). The engine's certificate shown on TLS is
// trusted only once the engine's confirmation Tb verifies and
// engine_certificate is that same certificate; it is pinned from then on.
// The PIN never travels.
func PairPIN(ctx context.Context, cfg *Config, hostPort, pin, deviceName, appVersion string) (Engine, error) {
	host, port, err := splitHostPort(hostPort)
	if err != nil {
		return Engine{}, err
	}
	cert, err := cfg.Identity(deviceName)
	if err != nil {
		return Engine{}, err
	}
	p := claimParams(deviceName, appVersion)
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	ok, err := pinExchange(ctx, DialOptions{Addr: addr, Certificate: &cert, TrustFirst: true}, pin, p)
	if err != nil {
		return Engine{}, err
	}
	fp, err := identity.FingerprintOfDER(ok.EngineCertificate)
	if err != nil {
		return Engine{}, fmt.Errorf("bad engine_certificate in pairing.pin_confirm: %w", err)
	}
	return finishPairing(ctx, cfg, &cert, key.NodePrivate{}, Engine{Name: ok.Engine.EngineName, FP: fp, Hosts: []string{host}, Port: port, DeviceID: ok.DeviceID}, p.DeviceName)
}

// pinExchange connects to the engine without being trusted yet and runs
// PINExchange on that connection, bound to the certificates of its TLS; the
// connection is closed before returning.
func pinExchange(ctx context.Context, o DialOptions, pin string, p koewire.PairingClaimParams) (*koewire.PairingPinConfirmResult, error) {
	c, err := dialUnauthenticated(ctx, o, p)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return PINExchange(ctx, c.RPC, pin, c.PeerCertificate(), c.OwnCertificate(), p)
}

// PINExchange runs CPace with the PIN over pairing.pin_exchange and
// pairing.pin_confirm on an unauthenticated connection, bound to the
// certificates of its TLS: shown, the engine's as TLS showed it, and own,
// the client's. The result is returned only when the engine's Tb verifies
// and engine_certificate is shown (the certificate CPace was bound to). An
// engine's refusal is a *PairingError; a Tb that does not verify or another
// engine_certificate wrap ErrPinMismatch. The PIN never travels.
func PINExchange(ctx context.Context, rt RoundTrip, pin string, shown, own []byte, p koewire.PairingClaimParams) (*koewire.PairingPinConfirmResult, error) {
	if len(shown) == 0 || len(own) == 0 {
		return nil, ErrPinMismatch
	}
	a, err := cpace.NewInitiator(pin, shown, own, nil)
	if err != nil {
		return nil, err
	}
	ex, err := callOver(ctx, rt, koewire.RPCPairingPinExchange,
		&koewire.PairingPinExchangeParams{Sid: a.SID(), Share: a.Share(), DeviceName: p.DeviceName, Client: p.Client})
	if err != nil {
		return nil, refused(err)
	}
	ta, err := a.Confirm(ex.Share)
	if err != nil {
		return nil, fmt.Errorf("the engine's pairing.pin_exchange share is not valid: %w", err)
	}
	ok, err := callOver(ctx, rt, koewire.RPCPairingPinConfirm, &koewire.PairingPinConfirmParams{Confirmation: ta})
	if err != nil {
		return nil, refused(err)
	}
	if err := a.Verify(ok.Confirmation); err != nil {
		return nil, fmt.Errorf("the engine's confirmation does not match: it does not know the PIN or the connection is intercepted: %w", ErrPinMismatch)
	}
	if !bytes.Equal(ok.EngineCertificate, shown) {
		return nil, fmt.Errorf("the engine's TLS certificate is not the one pairing.pin_confirm names: %w", ErrPinMismatch)
	}
	return ok, nil
}

// finishPairing reconnects with the client certificate and the pinned
// engine certificate (through Tailcat too, with node key k, when e has a
// Tailcat address), learns the engine_id from the welcome and saves the
// engine. Paired by its addresses, it registers k with remote.tailcat so
// that Tailcat admits this client from then on, and keeps the address the
// engine gives back.
func finishPairing(ctx context.Context, cfg *Config, cert *tls.Certificate, k key.NodePrivate, e Engine, deviceName string) (Engine, error) {
	o := Options{Engine: &e, Certificate: cert, DeviceName: deviceName, NodeKey: k}
	conn, err := Dial(ctx, o)
	if err != nil {
		return Engine{}, fmt.Errorf("paired, but the engine refused the new connection: %w", err)
	}
	defer conn.Close()
	info := conn.Welcome.Engine
	if info.EngineID == "" {
		return Engine{}, errors.New("the engine's welcome carries no engine_id")
	}
	e.EngineID = info.EngineID
	if e.Name == "" {
		e.Name = info.EngineName
	}
	if e.Tailcat != "" && !k.IsZero() && conn.Addr != ViaTailcat {
		// An engine without remote access keeps the link's address:
		// the connection by the addresses goes on working.
		res, err := Call(ctx, conn, koewire.RPCRemoteTailcat, &koewire.RemoteTailcatParams{NodeKey: k.Public().String()})
		if err == nil && res.Address != nil && *res.Address != "" {
			if _, perr := tailcatnet.ParseAddress(*res.Address); perr == nil {
				e.Tailcat = *res.Address
			}
		}
	}
	e.PairedAt = time.Now().UTC().Truncate(time.Second)
	if err := cfg.SaveEngine(e); err != nil {
		return Engine{}, err
	}
	return e, nil
}

func splitHostPort(s string) (string, int, error) {
	if host, port, err := net.SplitHostPort(s); err == nil {
		p, err := strconv.Atoi(port)
		if err != nil || p <= 0 || p > 65535 {
			return "", 0, fmt.Errorf("bad port in %q", s)
		}
		return host, p, nil
	}
	if s == "" {
		return "", 0, errors.New("no host")
	}
	return s, pairlink.DefaultPort, nil
}
