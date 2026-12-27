// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Register registers the KoeWire methods of the engine's alerts
// in reg: alert.list, waiting.list,
// alert.settings and alert.update_settings. The registry checks the role
// (alert.update_settings is the user's devices' and apps', never cli's).
func Register(reg *rpc.Registry, svc *Service) {
	rpc.Handle(reg, koewire.RPCAlertList, func(_ rpc.Call, _ *koewire.AlertListParams) (*koewire.AlertListResult, error) {
		return &koewire.AlertListResult{Alerts: svc.InForce()}, nil
	})
	rpc.Handle(reg, koewire.RPCWaitingList, func(_ rpc.Call, _ *koewire.WaitingListParams) (*koewire.WaitingListResult, error) {
		return &koewire.WaitingListResult{Alerts: svc.Waiting()}, nil
	})
	rpc.Handle(reg, koewire.RPCAlertSettings, func(_ rpc.Call, _ *koewire.AlertSettingsParams) (*koewire.AlertSettingsResult, error) {
		return &koewire.AlertSettingsResult{Settings: svc.Settings()}, nil
	})
	rpc.Handle(reg, koewire.RPCAlertUpdateSettings, func(_ rpc.Call, p *koewire.AlertUpdateSettingsParams) (*koewire.AlertUpdateSettingsResult, error) {
		if p.NeedsYou == nil && p.PlanFinished == nil && p.KoeMessage == nil && p.TurnEnded == nil {
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "at least one alert switch is required")
		}
		settings, err := svc.UpdateSettings(*p)
		if err != nil {
			return nil, rpc.Errorf(koewire.RPCErrorCodeInternal, "alert settings not saved: %v", err)
		}
		return &koewire.AlertUpdateSettingsResult{Settings: settings}, nil
	})
}
