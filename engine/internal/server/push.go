// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"

	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The devices' push channels: an
// iPhone or iPad registers with apns, an Android phone with fcm, and the
// engine keeps their token, keys and relay permit in the push relay's
// registrations and sends them its alerts through KoeCode's push relay. It
// announces push_relay while it has one (a binary built with the relay);
// without one it registers nothing, and a device gets alerts only while
// it is connected.

// SetPushRelay gives the server the push relay (before serving): the
// capability push_relay and the registrations use it. Without one the
// engine announces no push_relay and device.register_push answers
// unavailable.
func (s *Server) SetPushRelay(r *pushrelay.Relay) { s.relay.Store(r) }

// pushRelay is the relay, or nil.
func (s *Server) pushRelay() *pushrelay.Relay { return s.relay.Load() }

// registerPush is device.register_push: an apns or fcm token and the keys
// are checked as the relay checks them and kept for the device. The relay's permit the
// device got for this engine (relay_permit) is kept with them, opaque; a
// device that gives none gets nothing through the relay.
func (s *Server) registerPush(c rpc.Call, p *koewire.DeviceRegisterPushParams) (*koewire.DeviceRegisterPushResult, error) {
	relay := s.pushRelay()
	if relay == nil || (p.Provider != koewire.PushProviderApns && p.Provider != koewire.PushProviderFcm) {
		return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "this engine does not send alerts through "+string(p.Provider), texts.PushProviderUnavailable(string(p.Provider)))
	}
	reg := pushrelay.Registration{Provider: p.Provider}
	if p.Token != nil {
		reg.Token = *p.Token
	}
	if p.Environment != nil {
		reg.Environment = *p.Environment
	}
	if p.Keys != nil {
		reg.P256dh, reg.Auth = p.Keys.P256dh, p.Keys.Auth
	}
	if p.RelayPermit != nil {
		reg.Permit = *p.RelayPermit
	}
	dev := c.Principal.DeviceID
	if err := relay.Register(dev, reg); err != nil {
		return nil, s.pushError(dev, err, reg)
	}
	if _, still := s.cfg.Devices.Get(dev); !still {
		// Revoked while it registered: keep nothing of it.
		s.forgetPush(dev)
		return nil, rpc.Fail(koewire.RPCErrorCodeUnauthorized, "the device was unpaired", texts.DeviceUnpaired())
	}
	s.log.Info("push relay: device registered", "client", c.Principal.ClientID, "device", dev,
		"provider", string(p.Provider), "environment", string(reg.Environment), "relay_permit", reg.Permit != "")
	return nil, nil
}

// pushError is the rpc error of a registration the relay would not take,
// or could not save. The texts never carry a token nor a key.
func (s *Server) pushError(dev string, err error, reg pushrelay.Registration) error {
	switch {
	case errors.Is(err, pushrelay.ErrBadToken):
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "token: not a token of "+string(reg.Provider)+" the relay takes", texts.PushRelayBadToken())
	case errors.Is(err, pushrelay.ErrBadKeys):
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "keys: not a P-256 public key and a 16-byte auth secret", texts.PushRelayBadKeys())
	case errors.Is(err, pushrelay.ErrNoEnvironment):
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "environment: required for apns", texts.PushNoEnvironment())
	case errors.Is(err, pushrelay.ErrBadPermit):
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "relay_permit: not JSON text of at most 8192 bytes", texts.PushRelayBadPermit())
	case errors.Is(err, pushrelay.ErrBadEnvironment):
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "environment: unknown APNs environment "+string(reg.Environment), texts.PushBadEnvironment(string(reg.Environment)))
	}
	s.log.Error("push relay: cannot save a device's registration", "device", dev, "err", err)
	return rpc.Fail(koewire.RPCErrorCodeInternal, "the registration was not saved", texts.PushRelaySaveFailed())
}

// unregisterPush is device.unregister_push: the device's registration is
// deleted when it is of the provider named, or whatever it is without one.
func (s *Server) unregisterPush(c rpc.Call, p *koewire.DeviceUnregisterPushParams) (*koewire.DeviceUnregisterPushResult, error) {
	relay := s.pushRelay()
	if relay == nil {
		return nil, nil
	}
	dev := c.Principal.DeviceID
	had, err := relay.Unregister(dev, p.Provider)
	if err != nil {
		s.log.Error("push relay: cannot delete a device's registration", "device", dev, "err", err)
		return nil, rpc.Fail(koewire.RPCErrorCodeInternal, "the registration was not deleted", texts.PushRelaySaveFailed())
	}
	if had {
		s.log.Info("push relay: registration removed by the device", "device", dev)
	}
	return nil, nil
}

// forgetPush deletes the registration of a revoked or unpaired device.
func (s *Server) forgetPush(dev string) {
	if relay := s.pushRelay(); relay != nil {
		if err := relay.Forget(dev); err != nil {
			s.log.Error("push relay: cannot forget a device's registration", "device", dev, "err", err)
		}
	}
}
