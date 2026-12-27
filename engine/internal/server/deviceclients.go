// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// What the server exposes for the device rpcs (internal/devices):
// the clients that are connected, with what they can serve, and who sent
// each session's last prompt.

// clientIdentity is who a caller is across its connections: its paired
// device's id; the app of the engine's machine (the Mac app, the desktop
// app), as there is one, by its role; any other client (a command-line
// client) by its connection alone. stable says it comes back on another
// connection: false for the last kind, whose connection is all it is.
func clientIdentity(p *rpc.Principal) (id string, stable bool) {
	switch {
	case p.DeviceID != "":
		return p.DeviceID, true
	case p.Role == rpc.RoleMacApp || p.Role == rpc.RoleDesktopApp:
		return "app:" + string(p.Role), true
	}
	return p.ClientID, false
}

// notePrompt records the caller of c, a session.send, as the client of the
// session's last prompt, with its name and kind while its connection is
// open. Only session.send calls it: what the engine delivers on its own
// (its notices, a plan's, another session's message) is never the user's.
func (s *Server) notePrompt(sessionID string, c rpc.Call) {
	if s == nil || c.Principal == nil || sessionID == "" {
		return
	}
	id, _ := clientIdentity(c.Principal)
	if id == "" {
		return
	}
	pr := devices.Prompter{Identity: id}
	if conn, err := callConn(c); err == nil {
		st := conn.Client()
		pr.Name, pr.Kind = st.DeviceName, st.Kind
		if dev, ok := conn.Device(); ok && pr.Name == "" {
			pr.Name = dev.Name
		}
	}
	s.mu.Lock()
	s.prompts[strings.ToLower(sessionID)] = pr
	s.mu.Unlock()
}

// LastPrompt is the client that sent the session's last prompt
// (devices.Clients, clientIdentity). It lives in memory only.
func (s *Server) LastPrompt(sessionID string) (devices.Prompter, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.prompts[strings.ToLower(sessionID)]
	return id, ok
}

// forgetPrompts drops what the server remembers of a session that is gone.
func (s *Server) forgetPrompts(sessionID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.prompts, strings.ToLower(sessionID))
	s.mu.Unlock()
}

// DeviceClients are the authenticated, open connections that could serve a
// device rpc (devices.Clients), oldest first, with the device capabilities
// of their hello. Connections of role session, and those that did not say
// hello yet, are not listed.
func (s *Server) DeviceClients() []devices.Client {
	s.mu.Lock()
	conns := make([]*Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()

	var out []devices.Client
	for _, c := range conns {
		if dc, ok := c.deviceClient(); ok {
			out = append(out, dc)
		}
	}
	sortByConnected(out)
	return out
}

// deviceClient is c as internal/devices sees it; ok is false when c is not
// a candidate.
func (c *Conn) deviceClient() (devices.Client, bool) {
	if c.State() != StateAuthenticated || c.Closing() {
		return devices.Client{}, false
	}
	p := c.Principal()
	if p.Role == rpc.RoleSession || p.Role == rpc.RoleUnauthenticated || p.Role == "" {
		return devices.Client{}, false
	}
	st := c.Client()
	identity, _ := clientIdentity(p)
	dc := devices.Client{
		Identity:     identity,
		ClientID:     c.ID(),
		DeviceID:     p.DeviceID,
		Role:         p.Role,
		Kind:         st.Kind,
		Name:         st.DeviceName,
		Capabilities: st.Capabilities,
		ConnectedAt:  c.connectedAt,
	}
	if dc.Name == "" {
		if dev, ok := c.Device(); ok {
			dc.Name = dev.Name
		}
	}
	side := c.koewire()
	if side == nil || !side.authenticated {
		return devices.Client{}, false
	}
	// The engine sends rpc frames only to a client that announced
	// device_rpc (Capability); its device_capabilities say which.
	if st.Has(koewire.CapabilityDeviceRPC) {
		dc.Caps = st.DeviceCapabilities
	}
	dc.Conn = side
	return dc, true
}

// sortByConnected orders clients by when they connected, oldest first.
func sortByConnected(cs []devices.Client) {
	slices.SortFunc(cs, func(a, b devices.Client) int { return a.ConnectedAt.Compare(b.ConnectedAt) })
}

// connectedTime is the time a connection registered now gets: never the
// same as another's, so the most recent one is always one. s.mu is held.
func (s *Server) connectedTime() time.Time {
	t := time.Now()
	if !t.After(s.lastConnAt) {
		t = s.lastConnAt.Add(time.Nanosecond)
	}
	s.lastConnAt = t
	return t
}

// The server is what internal/devices chooses among.
var _ devices.Clients = (*Server)(nil)
