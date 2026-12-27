// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// unpairedMessage is the message of a revoked device's close {revoked}, in
// English, for logs.
const unpairedMessage = "the device was unpaired"

// RevokeDevice stops trusting the device with id: it leaves the store and
// every live connection of it gets close {revoked} and is closed at once.
func (s *Server) RevokeDevice(id string) (identity.Device, bool, error) {
	return s.revokeDevice(id, nil)
}

// revokeDevice is RevokeDevice leaving open caller (none when nil), the
// connection of the device's own device.unpair, which still owes the
// answer: it is halted as soon as the device leaves the store, so that
// nothing it sends from then on is acted on, and its answer closes it
// (koewireSide.Answer).
func (s *Server) revokeDevice(id string, caller *Conn) (identity.Device, bool, error) {
	dev, ok, err := s.cfg.Devices.Remove(id)
	if err != nil || !ok {
		return dev, ok, err
	}
	except := ""
	if caller != nil {
		caller.tc.Halt()
		except = caller.ID()
	}
	// Its push token goes with it.
	s.forgetPush(id)
	// Its loopback tunnels close before the answer: it is no longer in
	// the store, so no new one opens (loopback.Tunnels.Serve asks after
	// the CONNECT is on the registry).
	tunnels := s.tunnels.CloseDevice(id, loopback.WhyRevoked)
	n := s.disconnectDevice(id, except)
	s.cfg.Handler.DeviceRevoked(id)
	s.log.Info("device revoked", "device", id, "name", dev.Name, "connections_closed", n, "tunnels_closed", tunnels)
	return dev, true, nil
}

// disconnectDevice sends close {revoked} to every
// connection of the device but except and closes them after it; it returns
// how many there were.
func (s *Server) disconnectDevice(id, except string) int {
	s.mu.Lock()
	var conns []*Conn
	for c := range s.conns {
		if c.Closing() || (except != "" && c.ID() == except) {
			continue
		}
		if dev, ok := c.Device(); ok && dev.ID == id {
			conns = append(conns, c)
		}
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.revoke()
	}
	return len(conns)
}

// revoke sends c close {revoked}, in its encoding, and closes it after it.
// The close goes ahead of what is queued for c, which is dropped, and from
// then on nothing c's client sends is acted on (the transport stops
// handing on its frames once it is closing): a revoked device stops at
// once, however slowly its client reads, and the close is bound by the
// one frame being written and the close handshake.
func (c *Conn) revoke() {
	binary := true
	if p := c.koewire(); p != nil {
		binary = p.binary
	}
	c.closeKoeWireFirst(koewire.CloseCodeRevoked, unpairedMessage, binary)
}

// EndCaller closes the connection call c came on (going away, no reason)
// and returns a channel closed once it has ended. A connection ends when
// its client answered the close, or when the close handshake gave up:
// either way the frames before the close (the call's answer) reached the
// client or never will, so what the call takes down under it (its tunnel)
// may go. A call with no connection left gets a closed channel.
func (s *Server) EndCaller(c rpc.Call) <-chan struct{} {
	p, ok := c.Conn.(*koewireSide)
	if !ok {
		done := make(chan struct{})
		close(done)
		return done
	}
	if !p.c.Closing() {
		p.c.tc.GoAway("")
	}
	return p.c.tc.Ended()
}

// stillPaired reports whether c is a device's that the store still has.
func (c *Conn) stillPaired() bool {
	dev, ok := c.Device()
	if !ok {
		return false
	}
	_, ok = c.srv.cfg.Devices.Get(dev.ID)
	return ok
}

// EndTunnel ends the connections that came through the Tailcat tunnel
// with nodeKey and returns a channel
// closed once every one of them has ended: the tunnel under them may go
// then, and none loses its last frame with it. Those nobody is closing
// are closed with the close each is owed: close {revoked}, but going away
// for a device still paired (it replaced the key). A connection that is
// closing already (a revoked device's, disconnectDevice) or closes itself after its answer (the device.unpair
// caller) is only waited for. Every close ends within the transport's
// deadlines, so the channel is always closed.
func (s *Server) EndTunnel(nodeKey string) <-chan struct{} {
	s.mu.Lock()
	var conns []*Conn
	for c := range s.conns {
		peer := c.tc.Peer()
		if peer.Kind == transport.KindTailcat && peer.Principal.NodeKey == nodeKey {
			conns = append(conns, c)
		}
	}
	s.mu.Unlock()
	for _, c := range conns {
		switch {
		case c.Closing() || c.unpairCall.Load() != nil:
		case c.stillPaired():
			s.log.Info("closing a Tailcat connection: its device has another node key", "client", c.ID())
			c.tc.GoAway("")
		default:
			s.log.Info("closing a Tailcat connection: its node key is no longer admitted", "client", c.ID())
			c.revoke()
		}
	}
	done := make(chan struct{})
	go func() {
		for _, c := range conns {
			<-c.tc.Ended()
		}
		close(done)
	}()
	return done
}
