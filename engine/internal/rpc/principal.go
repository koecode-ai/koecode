// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package rpc is the engine's registry of KoeWire rpc methods: the typed handlers
// of the methods the schema says the engine serves (x-callee engine), and the
// one Dispatch that checks who may call them (x-auth, x-capability), runs them
// as the schema says (x-concurrency) and always answers with one rpc_result.
//
// It knows nothing of the connection it serves: it gets a Conn, which the
// transport implements. It does not import internal/transport or
// internal/session; only the generated KoeWire types (internal/wire/koewire).
package rpc

import (
	"slices"

	"koecode.ai/engine/internal/wire/koewire"
)

// Role is who a connection is, as admission decided: the values of x-auth.
// It is the generated koewire.Role, so koewire.Methods can be checked without
// conversions.
type Role = koewire.Role

// The roles of x-auth.
const (
	RoleUnauthenticated = koewire.RoleUnauthenticated
	RoleDevice          = koewire.RoleDevice
	RoleCLI             = koewire.RoleCLI
	RoleDesktopApp      = koewire.RoleDesktopApp
	RoleMacApp          = koewire.RoleMacApp
	RoleSession         = koewire.RoleSession
)

// Principal is who is calling: what the admission of a connection found, and
// what its hello announced. Every call of the connection gets the same one;
// it must not change after the connection's first call.
type Principal struct {
	Role Role
	// Local is true for a client of the engine's local Unix socket, false
	// for one that came by TCP: identity.import is only accepted locally.
	Local bool
	// UserOrigin is set by the local admission for a desktop_app client
	// when the engine runs with delegated cgroups: the admission then
	// knows the client is outside every session, job and project process
	// (a process cannot leave its cgroup), and what it sends is the user's
	// word (origin device). Without them a process may have
	// left its session's ancestry with setsid, and the desktop app's words
	// are local, as a cli's. Only desktop_app uses it: the Mac app's are
	// always the user's (its code signature tells it).
	UserOrigin bool
	// DeviceID is the paired device (role device).
	DeviceID string
	// NodeKey is the Tailcat node key of a client that came through the
	// tunnel ("nodekey:…"), "" for any other.
	NodeKey string
	// ClientID is the connection's id (welcome.client_id).
	ClientID string
	// Session is the session the caller belongs to, found by ancestry (role
	// session).
	Session string
	// Job is the plan agent's job the caller belongs to, found by ancestry
	// (role session, Session empty): set by the
	// admission of the local socket (transport.Config.JobOf).
	Job string
	// Client is what the client said it is in hello.
	Client koewire.ClientInfo
	// Caps are the capabilities the client announced in hello.
	Caps []koewire.Capability
	// DeviceCaps are the device rpcs the client can serve.
	DeviceCaps []koewire.DeviceCapability
}

// HasCapability reports whether the client announced c in hello.
func (p *Principal) HasCapability(c koewire.Capability) bool {
	return p != nil && slices.Contains(p.Caps, c)
}

// role is p's role; a call without a principal is unauthenticated.
func (p *Principal) role() Role {
	if p == nil {
		return RoleUnauthenticated
	}
	return p.Role
}
