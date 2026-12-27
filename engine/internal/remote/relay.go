// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"errors"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

func (s *Service) relayLocked() (*koewire.Relay, bool) {
	if fixed := s.cfg.fixedRelay(); fixed != nil {
		return fixed, true
	}
	return s.settings.relay(), false
}

// Snapshot the source for one attempt and all its retries. An own relay
// never inherits the default map, even as a fallback.
func (s *Service) nodeConfig(set Settings) tailcatnet.Config {
	cfg := tailcatnet.Config{StateDir: s.cfg.StateDir, Port: s.cfg.Port, AllowClient: s.cfg.AllowClient, Logger: s.log}
	r := set.relay()
	switch {
	case s.cfg.Region != nil:
		cfg.Region = s.cfg.Region
	case s.cfg.DERPMapURL != "":
		cfg.Own = &tailcatnet.RelaySource{URL: s.cfg.DERPMapURL, Form: tailcatnet.RelayMapURL}
	case r.Kind == koewire.RelayKindOwn:
		cfg.Own = &tailcatnet.RelaySource{URL: *r.URL, Form: set.form()}
	case r.Kind == koewire.RelayKindKoecode:
		cfg.Map = s.cfg.Relays
	}
	return cfg
}

// Set applies a complete patch. As with Rotate, the caller must run after
// (when non-nil) once the answer has been written or the connection lost.
func (s *Service) Set(ctx context.Context, patch *koewire.RemoteSetParams) (st koewire.RemoteStatus, after func(), err error) {
	s.edit.Lock()
	defer s.edit.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if patch.Enabled == nil && patch.Relay == nil {
		return st, nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "missing remote access setting")
	}
	next := s.settings
	if s.unread {
		// What the file holds is not known yet: the patch goes on top of it.
		saved, err := ReadSettings(s.cfg.ConfigDir)
		switch {
		case err == nil:
			next, s.settings = saved, saved
			s.settings.Enabled = new(false) // as it runs until this is saved
		case !errors.Is(err, jsonfile.ErrDamaged):
			s.log.Error("the remote settings cannot be read, nor changed", "err", err)
			return st, nil, rpc.New(koewire.RPCErrorCodeInternal, "cannot read remote settings")
		}
	}
	if patch.Enabled != nil {
		next.Enabled = new(*patch.Enabled)
	}
	changed := false
	var prepared *tailcatnet.Selection
	if r := patch.Relay; r != nil {
		current, fixed := s.relayLocked()
		if fixed {
			return st, nil, rpc.New(koewire.RPCErrorCodeConflict, "relay fixed by command line")
		}
		if !validRelay(r, "") {
			return st, nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "invalid relay setting")
		}
		changed = r.Kind != current.Kind || (r.URL != nil && *r.URL != *current.URL)
		if changed {
			next.Relay = cloneRelay(r)
			next.DERPMapURL = ""
			next.RelayForm = ""
			if r.Kind == koewire.RelayKindOwn || (r.Kind == koewire.RelayKindKoecode && next.On() && s.node != nil) {
				prepared, err = s.prepareLocked(ctx, next)
				if err != nil {
					return st, nil, err
				}
				if r.Kind == koewire.RelayKindOwn {
					next.RelayForm = prepared.Source().Form
				}
			}
		}
	}
	if s.closed || ctx.Err() != nil {
		return st, nil, rpc.New(koewire.RPCErrorCodeUnavailable, "remote access change cancelled")
	}
	var address string
	if prepared != nil && s.node != nil && next.On() {
		address, err = prepared.Address(s.node.Address())
		if err != nil {
			return st, nil, rpc.New(koewire.RPCErrorCodeInternal, "cannot prepare remote address")
		}
	}
	if err = next.save(s.cfg.ConfigDir); err != nil {
		s.log.Error("cannot save remote settings", "err", err)
		return st, nil, rpc.New(koewire.RPCErrorCodeInternal, "cannot save remote settings")
	}
	// Explicit on also changes the default pairing rule when a node
	// already runs. Reconciliation may publish the change itself.
	notify := changed || next.On() != s.settings.On() || (patch.Enabled != nil && s.settings.Enabled == nil)
	s.settings = next
	s.unread = false
	s.retry = 0
	if changed {
		s.cancelAttemptLocked()
		after = s.takeDownLocked("tailcat stopped: relay changed")
	}
	before := s.changed
	if closeNode := s.reconcileLocked(prepared); closeNode != nil {
		after = closeNode
	}
	if notify && before == s.changed {
		s.publishLocked()
	}
	st = s.statusLocked()
	if address != "" && s.attempt != nil {
		st.Address = &address
		st.RelayRegion = new(prepared.RegionCode())
	}
	return st, after, nil
}

// Keep serving and answering status during verification. The edit lock
// excludes other settings and rotation, but not shutdown or pairing changes.
func (s *Service) prepareLocked(parent context.Context, next Settings) (*tailcatnet.Selection, error) {
	ctx, cancel := context.WithTimeout(parent, s.cfg.StartTimeout)
	defer cancel()
	if s.closed || ctx.Err() != nil {
		return nil, rpc.New(koewire.RPCErrorCodeUnavailable, "remote access change cancelled")
	}
	gen := s.keyGen
	s.preparing = cancel
	s.mu.Unlock()
	p, err := tailcatnet.Prepare(ctx, s.nodeConfig(next))
	s.mu.Lock()
	s.preparing = nil
	if s.closed || gen != s.keyGen || parent.Err() != nil {
		return nil, rpc.New(koewire.RPCErrorCodeUnavailable, "remote access change cancelled")
	}
	if err != nil {
		code := koewire.RPCErrorCodeUnavailable
		if errors.Is(err, tailcatnet.ErrInvalidMap) || errors.Is(err, tailcatnet.ErrRelayURL) {
			code = koewire.RPCErrorCodeInvalidParams
		}
		if errors.Is(err, context.DeadlineExceeded) {
			err = tailcatnet.ErrNoRelay
		}
		return nil, rpc.Fail(code, "cannot verify relay", FailureReason(err))
	}
	return p, nil
}
