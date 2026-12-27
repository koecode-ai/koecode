// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// The loopback tunnel's side of the server (capability localhost_tunnel,
// ../protocol/schema/koewire/README.md «Loopback tunnel»): which devices are «live with the
// capability», loopback.ports and its event. The server is the only one
// that knows hellos and roles, so it keeps, by device, the count of its
// authenticated KoeWire connections of role device that announced
// localhost_tunnel. That count is the one place that says whether a
// device may have tunnels (serveConnect) and when its tunnels start their
// grace (Offline at zero, Online back from it), and its total turns the
// poll of the listening sockets on and off: the engine reads them only
// while such a device is connected.

// tunnelDevices is the count of live KoeWire connections with localhost_tunnel
// by device, under the server's tunnelMu.
type tunnelDevices map[string]int

// newLoopback makes the server's one read of the listening sockets, which
// publishes loopback.ports_changed on every change of the list.
func (s *Server) newLoopback(cfg loopback.ListenersConfig) *loopback.Listeners {
	cfg.OnChange = s.publishLoopbackPorts
	return loopback.NewListeners(cfg)
}

// Loopback is the engine's one read of its listening sockets and its
// admission rule: what loopback.ports lists and a tunnel may reach.
func (s *Server) Loopback() *loopback.Listeners { return s.loopback }

// newTunnels makes the registry of the loopback tunnels, on the server's
// read of the listening sockets.
func (s *Server) newTunnels(cfg loopback.TunnelsConfig) *loopback.Tunnels {
	cfg.Listeners, cfg.Logger = s.loopback, s.log
	return loopback.NewTunnels(cfg)
}

// Tunnels is the registry of the loopback tunnels.
func (s *Server) Tunnels() *loopback.Tunnels { return s.tunnels }

// serveConnect is the transport's CONNECT of a trusted device: a tunnel
// when the device is still in the store and has a live KoeWire connection with
// localhost_tunnel (TunnelDevice) and the connection's identity is still
// the engine's, asked once the CONNECT is on the registry: a revocation or
// a CloseTLS that runs meanwhile either finds the tunnel there or makes
// this refuse it. A device waiting out its grace has no such KoeWire
// connection, so it opens no new tunnel.
func (s *Server) serveConnect(req transport.ConnectRequest) {
	id := req.Device.ID
	s.tunnels.Serve(loopback.Request{Device: id, Conn: req.Conn, Reader: req.Reader, HTTP: req.Request, Remote: req.Request.RemoteAddr},
		func() bool {
			_, trusted := s.cfg.Devices.Get(id)
			return trusted && req.Current() && s.TunnelDevice(id)
		})
}

// TunnelDevice reports whether device has an authenticated KoeWire connection
// of role device open that announced localhost_tunnel: whether it may
// have tunnels now.
func (s *Server) TunnelDevice(device string) bool {
	s.tunnelMu.Lock()
	defer s.tunnelMu.Unlock()
	return s.tunnelConns[device] > 0
}

// countTunnelConn counts c once its hello is welcomed when it is a
// device's authenticated connection that announced localhost_tunnel. A
// connection that is already closed is not counted: its unregister ran or
// will find it uncounted.
func (s *Server) countTunnelConn(c *Conn) {
	p := c.Principal()
	if p.Role != rpc.RoleDevice || p.DeviceID == "" || !p.HasCapability(koewire.CapabilityLocalhostTunnel) {
		return
	}
	s.tunnelMu.Lock()
	defer s.tunnelMu.Unlock()
	if c.tunnelCounted || c.State() != StateAuthenticated {
		return
	}
	c.tunnelCounted = true
	if s.tunnelConns[p.DeviceID]++; s.tunnelConns[p.DeviceID] == 1 {
		s.tunnels.Online(p.DeviceID)
	}
	s.watchLoopbackLocked()
}

// uncountTunnelConn takes c off the count when it was on it (unregister).
func (s *Server) uncountTunnelConn(c *Conn) {
	s.tunnelMu.Lock()
	defer s.tunnelMu.Unlock()
	if !c.tunnelCounted {
		return
	}
	c.tunnelCounted = false
	dev := c.Principal().DeviceID
	if s.tunnelConns[dev]--; s.tunnelConns[dev] <= 0 {
		delete(s.tunnelConns, dev)
		// Its tunnels outlive it for the grace (loopback.OfflineGrace).
		s.tunnels.Offline(dev)
	}
	s.watchLoopbackLocked()
}

// watchLoopbackLocked polls the listening sockets while some device is
// live with localhost_tunnel, and not otherwise. tunnelMu is held, so the
// poll follows the count in order; the poll's own goroutine never takes
// it (it publishes under koewiremu and mu only).
func (s *Server) watchLoopbackLocked() {
	on := len(s.tunnelConns) > 0
	if on == s.loopback.Watching() {
		return
	}
	s.loopback.SetWatching(on)
	s.log.Info("listening sockets poll", "on", on, "devices", len(s.tunnelConns))
}

// publishLoopbackPorts publishes the new list of admitted ports
// (loopback.ports_changed) to the connections that announced
// localhost_tunnel. It runs on the poll's goroutine.
func (s *Server) publishLoopbackPorts(ports []int) {
	if err := s.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.LoopbackPortsChanged{Ports: loopbackPorts(ports)}); err != nil {
		s.log.Error("loopback.ports_changed not published", "err", err)
	}
}

// loopbackPorts is ports in KoeWire.
func loopbackPorts(ports []int) []koewire.LoopbackPort {
	out := make([]koewire.LoopbackPort, 0, len(ports))
	for _, p := range ports {
		out = append(out, koewire.LoopbackPort{Port: int64(p)})
	}
	return out
}

// loopbackPortsCall is loopback.ports: the admitted ports now, from the
// shared read (at most loopback.CacheTTL old).
func (s *Server) loopbackPortsCall(rpc.Call, *koewire.LoopbackPortsParams) (*koewire.LoopbackPortsResult, error) {
	return &koewire.LoopbackPortsResult{Ports: loopbackPorts(s.loopback.Ports())}, nil
}
