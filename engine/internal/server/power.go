// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// RegisterPower answers engine.power with onBattery, which tells whether
// the machine runs on battery; unavailable when it is nil.
func RegisterPower(reg *rpc.Registry, onBattery func() bool) {
	rpc.Handle(reg, koewire.RPCEnginePower, func(rpc.Call, *koewire.EnginePowerParams) (*koewire.EnginePowerResult, error) {
		if onBattery == nil {
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the power source is not available")
		}
		return &koewire.EnginePowerResult{OnBattery: onBattery()}, nil
	})
}
