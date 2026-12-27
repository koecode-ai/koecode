// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"time"

	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The alerts' commands (koecode alerts): alert.status and alert.test, for
// the cli role only (x-auth). None of their answers carries a token, a key
// nor a permit.

// alertsTestWait bounds how long alert.test waits for the test alert's
// fate (a failed item is retried up to 3 times, each wait capped at a
// minute).
const alertsTestWait = 100 * time.Second

// Why alert.test sent nothing.
const (
	alertsReasonNoRelay   = "no_relay"
	alertsReasonNoDevices = pushrelay.ReasonNoDevices
	alertsReasonPending   = "pending"
)

// testAlertTitle is the test alert's English title, written as it is
// (push_title); alerts_test_push is its body.
const testAlertTitle = "Test alert"

func (s *Server) registerAlertMethods() {
	rpc.Handle(s.reg, koewire.RPCAlertStatus, s.alertsStatus)
	rpc.Handle(s.reg, koewire.RPCAlertTest, s.alertsTest)
}

// SetAlertSettings gives alert.status access to the four alert switches before serving.
func (s *Server) SetAlertSettings(read func() koewire.AlertSettings) { s.alertSettings.Store(&read) }

// SetPushRelayUnavailable says the binary has a push relay but its
// registrations could not be opened (before serving): the alerts' commands
// then answer unavailable instead of «no relay».
func (s *Server) SetPushRelayUnavailable() { s.relayBroken.Store(true) }

// relayOrFail is the relay, nil for a binary without one, or the error of
// an engine whose relay could not open its registrations.
func (s *Server) relayOrFail() (*pushrelay.Relay, error) {
	if r := s.pushRelay(); r != nil {
		return r, nil
	}
	if s.relayBroken.Load() {
		return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "the engine's push relay is not available: its registrations could not be opened", texts.AlertsUnavailable())
	}
	return nil, nil
}

// alertsStatus is alert.status: the user's four switches, whether the
// engine has the relay, and every paired device's registration, oldest
// pairing first. The switches are the engine's, the same for every device.
func (s *Server) alertsStatus(rpc.Call, *koewire.AlertStatusParams) (*koewire.AlertStatusResult, error) {
	relay, err := s.relayOrFail()
	if err != nil {
		return nil, err
	}
	var regs map[string]pushrelay.DeviceStatus
	if relay != nil {
		regs = relay.Status()
	}
	out := &koewire.AlertStatusResult{Relay: relay != nil, Devices: []koewire.PushDeviceStatus{}}
	if read := s.alertSettings.Load(); read != nil {
		settings := (*read)()
		out.Settings = &settings
	}
	for _, d := range s.cfg.Devices.List() {
		ds := koewire.PushDeviceStatus{DeviceID: d.ID}
		if d.Name != "" {
			name := d.Name
			ds.Name = &name
		}
		if r, ok := regs[d.ID]; ok {
			ds.Provider = &r.Provider
			if r.Environment != "" {
				ds.Environment = &r.Environment
			}
			at := r.At
			ds.RegisteredAt = &at
			if r.Permit {
				ds.RelayPermit = &r.Permit
			}
		}
		out.Devices = append(out.Devices, ds)
	}
	return out, nil
}

// alertsTest is alert.test: the test alert to every device registered
// with the relay, connected or not, and what became of it on each.
func (s *Server) alertsTest(c rpc.Call, _ *koewire.AlertTestParams) (*koewire.AlertTestResult, error) {
	relay, err := s.relayOrFail()
	if err != nil {
		return nil, err
	}
	out := &koewire.AlertTestResult{PushDeliveries: []koewire.PushDelivery{}}
	if relay == nil {
		reason := alertsReasonNoRelay
		out.Reason = &reason
		return out, nil
	}
	ctx, cancel := context.WithTimeout(c.Ctx, alertsTestWait)
	defer cancel()
	res, err := relay.Test(ctx, texts.AlertsTestPush(s.EngineName()), texts.PushTitle(testAlertTitle))
	if err != nil {
		// Still being retried when the command stopped waiting.
		reason := alertsReasonPending
		out.Reason = &reason
		return out, nil
	}
	for _, d := range res.Deliveries {
		if d.Result != pushrelay.ResultSent {
			s.log.Info("push relay: test alert not sent", "device", d.DeviceID, "result", d.Result)
		}
		out.PushDeliveries = append(out.PushDeliveries, koewire.PushDelivery{DeviceID: d.DeviceID, Result: d.Result})
	}
	if len(out.PushDeliveries) == 0 {
		reason := alertsReasonNoDevices
		if res.Reason != "" && res.Reason != pushrelay.ReasonNoDevices {
			reason = res.Reason
		}
		out.Reason = &reason
	}
	s.log.Info("push relay: test alert", "client", c.Principal.ClientID, "devices", len(res.Deliveries), "sent", res.Sent(), "reason", res.Reason)
	return out, nil
}
