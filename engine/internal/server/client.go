// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"slices"

	"koecode.ai/engine/internal/wire/koewire"
)

// ClientState is what one client's hello said (Conn.Client), as its
// principal keeps it.
type ClientState struct {
	// Hello is set once the client sent hello.
	Hello bool
	// ProtocolVersion and MinProtocolVersion of the client (0 before hello).
	ProtocolVersion    int64
	MinProtocolVersion int64
	AppVersion         string
	// Kind is hello.client.kind.
	Kind koewire.ClientKind
	// IsTablet: hello.client.is_tablet.
	IsTablet bool
	// DeviceName: hello.client.device_name.
	DeviceName string
	// Capabilities the client announced.
	Capabilities []koewire.Capability
	// DeviceCapabilities are the device RPCs the client can answer.
	DeviceCapabilities []koewire.DeviceCapability
}

// Has reports whether the client announced the capability.
func (s ClientState) Has(c koewire.Capability) bool { return slices.Contains(s.Capabilities, c) }

// ClientInfo is the client's identity as device.list shows it, nil before
// hello.
func (s ClientState) ClientInfo() *koewire.ClientInfo {
	if !s.Hello || s.Kind == "" {
		return nil
	}
	info := &koewire.ClientInfo{Kind: s.Kind, DeviceName: s.DeviceName, AppVersion: s.AppVersion}
	if s.IsTablet {
		yes := true
		info.IsTablet = &yes
	}
	return info
}

// helloVersions are the protocol versions a client's hello said.
type helloVersions struct{ protocol, min int64 }

// welcomed builds the connection's principal from the admission's and what
// hello h says, before the welcome; nothing was dispatched yet.
func (c *Conn) welcomed(h *koewire.Hello) {
	p := *c.Principal()
	p.Client = h.Client
	p.Caps = slices.Clone(h.Capabilities)
	p.DeviceCaps = slices.Clone(h.DeviceCapabilities)
	c.principal.Store(&p)
	c.versions.Store(&helloVersions{protocol: h.ProtocolVersion, min: h.MinProtocolVersion})
}

// Client is the client's state: what its principal says of its hello.
func (c *Conn) Client() ClientState {
	v := c.versions.Load() // stored after the principal
	if v == nil {
		return ClientState{}
	}
	p := c.Principal()
	return ClientState{
		Hello:              true,
		ProtocolVersion:    v.protocol,
		MinProtocolVersion: v.min,
		AppVersion:         p.Client.AppVersion,
		Kind:               p.Client.Kind,
		IsTablet:           p.Client.IsTablet != nil && *p.Client.IsTablet,
		DeviceName:         p.Client.DeviceName,
		Capabilities:       slices.Clone(p.Caps),
		DeviceCapabilities: slices.Clone(p.DeviceCaps),
	}
}
