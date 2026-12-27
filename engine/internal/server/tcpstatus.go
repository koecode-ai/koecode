// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"net"
	"reflect"
	"slices"

	"koecode.ai/engine/internal/localnet"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// LocalOnly refuses a call that did not come over the local socket: the
// identity's methods are the Mac app's, on its own engine.
func LocalOnly(c rpc.Call, method string) error {
	if c.Principal == nil || !c.Principal.Local {
		return rpc.Errorf(koewire.RPCErrorCodeUnauthorized, "%s is only accepted over the engine's local socket", method)
	}
	return nil
}

// engineTCPStatus answers engine.tcp_status, for mac_app over the local
// socket only.
func (s *Server) engineTCPStatus(c rpc.Call, _ *koewire.EngineTcpStatusParams) (*koewire.EngineTcpStatusResult, error) {
	if err := LocalOnly(c, koewire.MethodEngineTcpStatus); err != nil {
		return nil, err
	}
	return &koewire.EngineTcpStatusResult{Tcp: s.direct.Load().status.Tcp}, nil
}

// DirectConfig callbacks run serially. Never call RefreshDirect while
// holding a port or pairing lock. Read returns one consistent observation.
// Apply returns pairlink.ErrAddress for an invalid endpoint. It persists before changing the port and returns the detached, closed
// listener from ListenTLS or WrapTLS, if any.
type DirectConfig struct {
	Read  func() DirectState
	Apply func(localnet.Settings) (net.Listener, error)
	// Announcement may reconcile discovery with the current port first.
	Announcement func(DirectState) *koewire.Announcement
}

// DirectState is a point-in-time observation. Port is the bound port,
// zero while not listening. Returned pointers must remain immutable.
type DirectState struct {
	Enabled           bool
	AdditionalAddress string
	TCP               koewire.TcpStatus
	Port              int
	Hosts             pairlink.LinkHosts
}

type directSnapshot struct {
	port   int
	status koewire.LocalNetworkStatus
}

// DirectAddresses gives pairing a consistent copy without acquiring any
// locks or calling back into the port.
func (s *Server) DirectAddresses() (int, []koewire.DirectAddress) {
	snap := s.direct.Load()
	if snap == nil {
		return 0, []koewire.DirectAddress{}
	}
	return snap.port, slices.Clone(snap.status.Addresses)
}

// RefreshDirect samples the latest inputs after a port, discovery or network
// signal. The first snapshot seeds the comparison without publishing.
func (s *Server) RefreshDirect() {
	s.directMu.Lock()
	defer s.directMu.Unlock()
	s.refreshDirectLocked()
}

func (s *Server) refreshDirectLocked() koewire.LocalNetworkStatus {
	d := DirectState{TCP: koewire.TcpStatus{State: koewire.TcpStateNone}}
	cfg := s.cfg.Direct
	if cfg != nil {
		d = cfg.Read()
	}
	if !d.Enabled || d.TCP.State != koewire.TcpStateListening {
		d.Port = 0
	}
	st := koewire.LocalNetworkStatus{
		Enabled:           d.Enabled,
		Tcp:               d.TCP,
		AdditionalAddress: new(d.AdditionalAddress),
		Addresses:         d.Hosts.Addresses(d.Enabled, d.Port, d.AdditionalAddress),
		Announcement:      &koewire.Announcement{State: koewire.AnnouncementStateOff},
	}
	if cfg != nil && cfg.Announcement != nil {
		st.Announcement = cfg.Announcement(d)
	}
	before := s.direct.Swap(&directSnapshot{port: d.Port, status: st})
	if before != nil && !reflect.DeepEqual(before.status, st) {
		if err := s.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.LocalNetworkChanged{Status: st}); err != nil {
			s.log.Warn("cannot publish local_network.changed", "err", err)
		}
	}
	return st
}

func (s *Server) localNetworkStatus(rpc.Call, *koewire.LocalNetworkStatusParams) (*koewire.LocalNetworkStatusResult, error) {
	return &koewire.LocalNetworkStatusResult{Status: s.direct.Load().status}, nil
}

func (s *Server) localNetworkSet(c rpc.Call, p *koewire.LocalNetworkSetParams) (*koewire.LocalNetworkSetResult, error) {
	if p.Enabled == nil && p.AdditionalAddress == nil {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "missing local network setting")
	}
	s.directMu.Lock()
	defer s.directMu.Unlock()
	if s.cfg.Direct == nil {
		return nil, rpc.New(koewire.RPCErrorCodeUnavailable, "local network setting unavailable")
	}
	listener, err := s.cfg.Direct.Apply(localnet.Settings{Enabled: p.Enabled, AdditionalAddress: p.AdditionalAddress})
	if errors.Is(err, pairlink.ErrAddress) {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "invalid additional address")
	}
	if err != nil {
		s.log.Error("cannot save the setting of connections from the local network", "err", err)
		return nil, rpc.New(koewire.RPCErrorCodeInternal, "cannot save the setting")
	}
	if listener != nil {
		var caller *transport.Conn
		if side, ok := c.Conn.(*koewireSide); ok {
			caller = side.c.tc
		}
		after := transport.RetireTCP(listener, caller, func() { <-s.EndCaller(c) })
		c.AfterAnswer(func(*koewire.RPCResult, bool) { after() })
	}
	return &koewire.LocalNetworkSetResult{Status: s.refreshDirectLocked()}, nil
}

// CloseTLS closes every TLS connection (the devices'), their loopback
// tunnels included: what they were admitted with changed. It returns how
// many KoeWire connections it closed.
func (s *Server) CloseTLS() int {
	if n := s.tunnels.CloseAll(loopback.WhyIdentity); n > 0 {
		s.log.Info("loopback tunnels closed: the identity was handed over or undone", "tunnels", n)
	}
	return s.tr.CloseTLS()
}
