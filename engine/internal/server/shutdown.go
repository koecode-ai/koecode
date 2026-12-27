// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Shutdowner stops the engine for good (engine.shutdown, «Quit and stop
// sessions»): the engine's (cmd/koecode), which
// answers, stops its sessions, processes and plan agents and exits with
// status 0.
type Shutdowner interface {
	Shutdown(rpc.Call) error
}

// RegisterShutdown answers engine.shutdown with s (x-auth: mac_app and desktop_app);
// unavailable when s is nil. The answer goes out before the engine closes
// the connections.
func RegisterShutdown(reg *rpc.Registry, s Shutdowner) {
	rpc.Handle(reg, koewire.RPCEngineShutdown, func(c rpc.Call, _ *koewire.EngineShutdownParams) (*koewire.EngineShutdownResult, error) {
		if s == nil {
			return nil, rpc.New(koewire.RPCErrorCodeUnavailable, "this engine cannot be shut down from a client")
		}
		if err := s.Shutdown(c); err != nil {
			return nil, err
		}
		return &koewire.EngineShutdownResult{}, nil
	})
}
