// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"errors"

	"tailscale.com/types/key"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Register answers the remote.* methods with s.
func Register(reg *rpc.Registry, s *Service) {
	rpc.Handle(reg, koewire.RPCRemoteForward, s.fwd.open)
	rpc.Handle(reg, koewire.RPCRemoteForwardRoute, s.fwd.route)
	rpc.Handle(reg, koewire.RPCRemoteForwardClose, s.fwd.closeRequest)
	rpc.Handle(reg, koewire.RPCRemoteForwardKey, s.fwd.forwardKey)
	rpc.Handle(reg, koewire.RPCRemoteTailcat, s.registerNodeKey)
	rpc.Handle(reg, koewire.RPCRemoteStatus, func(rpc.Call, *koewire.RemoteStatusParams) (*koewire.RemoteStatusResult, error) {
		return &koewire.RemoteStatusResult{Status: s.Status()}, nil
	})
	rpc.Handle(reg, koewire.RPCRemoteSet, func(c rpc.Call, p *koewire.RemoteSetParams) (*koewire.RemoteSetResult, error) {
		st, after, err := s.Set(c.Ctx, p)
		if err != nil {
			return nil, err
		}
		// The tunnel closes once the answer is written (or known not to
		// be), and a device that turned it off through the tunnel got it.
		// A call that takes no tunnel down leaves its caller connected.
		if after != nil {
			c.AfterAnswer(func(*koewire.RPCResult, bool) { s.afterCaller(c, after) })
		}
		return &koewire.RemoteSetResult{Status: st}, nil
	})
	rpc.Handle(reg, koewire.RPCRemoteRotate, func(c rpc.Call, _ *koewire.RemoteRotateParams) (*koewire.RemoteRotateResult, error) {
		st, after, err := s.Rotate(RotateWait)
		if err != nil {
			s.log.Error("cannot rotate the remote address", "err", err)
			return nil, rpc.New(koewire.RPCErrorCodeInternal, "cannot save the new keys")
		}
		// The old tunnel goes once the answer is written, as with
		// remote.set; without one, nothing goes.
		if after != nil {
			c.AfterAnswer(func(*koewire.RPCResult, bool) { s.afterCaller(c, after) })
		}
		return &koewire.RemoteRotateResult{Status: st}, nil
	})
}

// RegisterUnavailable registers the remote.* methods on reg answering
// unavailable: for an engine whose remote access service is not up.
func RegisterUnavailable(reg *rpc.Registry) {
	unavailable := func() error {
		return rpc.New(koewire.RPCErrorCodeUnavailable, "remote access is not available in this engine yet")
	}
	rpc.Handle(reg, koewire.RPCRemoteStatus, func(rpc.Call, *koewire.RemoteStatusParams) (*koewire.RemoteStatusResult, error) {
		return nil, unavailable()
	})
	rpc.Handle(reg, koewire.RPCRemoteSet, func(rpc.Call, *koewire.RemoteSetParams) (*koewire.RemoteSetResult, error) {
		return nil, unavailable()
	})
	rpc.Handle(reg, koewire.RPCRemoteTailcat, func(rpc.Call, *koewire.RemoteTailcatParams) (*koewire.RemoteTailcatResult, error) {
		return nil, unavailable()
	})
	rpc.Handle(reg, koewire.RPCRemoteRotate, func(rpc.Call, *koewire.RemoteRotateParams) (*koewire.RemoteRotateResult, error) {
		return nil, unavailable()
	})
	rpc.Handle(reg, koewire.RPCRemoteForward, func(rpc.Call, *koewire.RemoteForwardParams) (*koewire.RemoteForwardResult, error) {
		return nil, unavailable()
	})
	rpc.Handle(reg, koewire.RPCRemoteForwardRoute, func(rpc.Call, *koewire.RemoteForwardRouteParams) (*koewire.RemoteForwardRouteResult, error) {
		return nil, unavailable()
	})
	rpc.Handle(reg, koewire.RPCRemoteForwardClose, func(rpc.Call, *koewire.RemoteForwardCloseParams) (*koewire.RemoteForwardCloseResult, error) {
		return nil, unavailable()
	})
	rpc.Handle(reg, koewire.RPCRemoteForwardKey, func(rpc.Call, *koewire.RemoteForwardKeyParams) (*koewire.RemoteForwardKeyResult, error) {
		return nil, unavailable()
	})
}

// registerNodeKey is remote.tailcat: the calling device's node key, kept
// with the device (one per device, a new one replaces the old), and the
// engine's address while it runs. Through the tunnel a device may only
// register its own tunnel's key.
func (s *Service) registerNodeKey(c rpc.Call, p *koewire.RemoteTailcatParams) (*koewire.RemoteTailcatResult, error) {
	if s.cfg.Devices == nil {
		return nil, rpc.New(koewire.RPCErrorCodeUnavailable, "remote access is not available in this engine")
	}
	var k key.NodePublic
	if err := k.UnmarshalText([]byte(p.NodeKey)); err != nil || k.IsZero() {
		return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "node_key is not a node key")
	}
	text := k.String()
	if c.Principal.NodeKey != "" && c.Principal.NodeKey != text {
		return nil, rpc.New(koewire.RPCErrorCodeConflict, "over Tailcat a device registers its own tunnel's node key only")
	}
	if c.Principal.DeviceID == "" {
		return nil, rpc.New(koewire.RPCErrorCodeUnauthorized, "only a paired device has a node key")
	}
	_, err := s.cfg.Devices.SetNodeKey(c.Principal.DeviceID, text)
	switch {
	case errors.Is(err, identity.ErrNodeKeyTaken):
		return nil, rpc.New(koewire.RPCErrorCodeConflict, "the node key belongs to another device")
	case errors.Is(err, identity.ErrNoDevice):
		return nil, rpc.New(koewire.RPCErrorCodeUnauthorized, "the device is no longer paired")
	case err != nil:
		s.log.Error("cannot save a device's node key", "device", c.Principal.DeviceID, "err", err)
		return nil, rpc.New(koewire.RPCErrorCodeInternal, "cannot save the node key")
	}
	s.log.Info("device node key registered", "device", c.Principal.DeviceID, "over_tailcat", c.Principal.NodeKey != "")
	res := &koewire.RemoteTailcatResult{}
	if addr := s.Address(); addr != "" {
		res.Address = &addr
	}
	return res, nil
}
