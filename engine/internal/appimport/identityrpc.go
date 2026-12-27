// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"log/slog"
	"slices"
	"strings"
	"sync"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/wire/koewire"
)

// IdentityPort is the engine's TCP port for devices as the hand-over needs
// it: told when the identity is handed over.
type IdentityPort interface {
	// Status is where the port stands now (server.TCPPort's).
	Status() koewire.TcpStatus
	// IdentityImported is told after an identity.import: a port waiting
	// for an identity opens. It tries once before it returns, so the
	// Status that follows says listening, or awaiting_port while the
	// address is taken (nothing tries again until the next import or a
	// restart).
	IdentityImported()
}

// Identity answers identity.import: the hand-over of
// the Mac app's identity and trusted devices to its own engine.
type Identity struct {
	Handover *Handover
	Identity *identity.Identity
	Devices  *identity.Devices
	// Server closes the TLS connections when what they were admitted with
	// changes.
	Server *server.Server
	// Pairing is the pairing window, closed too (its link carries the
	// fingerprint); nil when there is none.
	Pairing *pairing.Pairing
	// TCP is the engine's TCP port for devices; nil when there is none.
	TCP IdentityPort
	Log *slog.Logger

	// mu serializes the calls.
	mu sync.Mutex
}

// RegisterIdentity answers identity.import with id.
func RegisterIdentity(reg *rpc.Registry, id *Identity) {
	rpc.Handle(reg, koewire.RPCIdentityImport, id.importIdentity)
}

func (h *Identity) log() *slog.Logger { return orDiscard(h.Log) }

// tcpStatus is where the engine's TCP port stands.
func (h *Identity) tcpStatus() koewire.TcpStatus {
	if h.TCP == nil {
		return koewire.TcpStatus{State: koewire.TcpStateNone}
	}
	return h.TCP.Status()
}

// closePairing closes an open pairing window.
func (h *Identity) closePairing() {
	if h.Pairing != nil {
		h.Pairing.Close()
	}
}

// importIdentity answers identity.import: the Mac app hands over its key,
// certificate and trusted devices. Only mac_app may call it (x-auth), and
// only over the local socket. Everything is checked before anything is
// written (invalid_params, nothing changes); then the hand-over is recorded
// and applied (Handover: the app's devices of app_trusted_devices, its only
// devices, replace those of an earlier import, the identity is replaced),
// the TLS connections are closed, and so is an open pairing window, whose
// link carries the old fingerprint. Last, the TCP port waiting for an
// identity opens.
func (h *Identity) importIdentity(c rpc.Call, p *koewire.IdentityImportParams) (*koewire.IdentityImportResult, error) {
	if err := server.LocalOnly(c, koewire.MethodIdentityImport); err != nil {
		return nil, err
	}
	key, cert, err := ParseAppIdentity(p.PrivateKey, p.Certificate)
	if err != nil {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, err.Error())
	}
	var app []identity.Device
	if len(p.AppTrustedDevices) > 0 {
		if app, err = ParseAppTrustedDevices(p.AppTrustedDevices); err != nil {
			return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "app_trusted_devices: "+err.Error())
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	before := h.trustSnapshot()
	res, err := h.Handover.Import(HandoverImport{Key: key, Cert: cert, AppDevices: app})
	if err != nil {
		h.log().Error("identity.import: cannot store the identity", "err", err)
		return nil, err
	}
	// An import that changed nothing (the same identity and devices again)
	// leaves the connections be; otherwise none keeps what it was admitted
	// with (a device no longer in the list is no longer trusted).
	closed := 0
	if h.trustSnapshot() != before {
		closed = h.Server.CloseTLS()
	}
	h.closePairing()
	if h.TCP != nil {
		h.TCP.IdentityImported()
	}
	engineID := h.Identity.EngineID()
	total := len(h.Devices.List())
	tcp := h.tcpStatus()
	h.log().Info("identity imported", "engine_id", engineID, "app_devices", len(app), "devices_added", res.Added, "devices", total,
		"connections_closed", closed, "tcp", tcp.State)
	return &koewire.IdentityImportResult{EngineID: engineID, DevicesAdded: int64(res.Added), Devices: int64(total), Tcp: tcp}, nil
}

// trustSnapshot is what a TLS connection is admitted with: the engine's
// certificate and the devices it trusts (id and certificate).
func (h *Identity) trustSnapshot() string {
	var b strings.Builder
	b.Write(h.Identity.CertificateDER())
	devs := h.Devices.List()
	keys := make([]string, 0, len(devs))
	for _, d := range devs {
		keys = append(keys, d.ID+"\x00"+string(d.CertificateDER))
	}
	slices.Sort(keys)
	for _, k := range keys {
		b.WriteString("\x01")
		b.WriteString(k)
	}
	return b.String()
}
