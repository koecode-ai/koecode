// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"time"

	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The engine's updates:
// engine.update_status for every client of the user's (x-auth), and the
// engine.notice that tells them a newer version is out. Applying and
// restarting (engine.update_apply, engine.restart_when_idle) are the
// engine's, registered by cmd/koecode with RegisterUpdateActions.

// SetUpdates gives the server the engine's update service (before
// serving). Its status names what a waiting update or restart waits for
// (update_holders).
func (s *Server) SetUpdates(u *updater.Service) {
	s.updates.Store(u)
}

func (s *Server) registerUpdateMethods() {
	rpc.Handle(s.reg, koewire.RPCEngineUpdateStatus, s.updateStatus)
}

// UpdateActions applies an update and restarts the engine: the engine's
// (cmd/koecode), which stops it and exits.
type UpdateActions interface {
	UpdateApply(rpc.Call, *koewire.EngineUpdateApplyParams) (*koewire.EngineUpdateApplyResult, error)
	RestartWhenIdle(rpc.Call, *koewire.EngineRestartWhenIdleParams) (*koewire.EngineRestartWhenIdleResult, error)
}

// RegisterUpdateActions answers engine.update_apply and
// engine.restart_when_idle with a; unavailable when a is nil.
// Their x-auth keeps the session role out.
func RegisterUpdateActions(reg *rpc.Registry, a UpdateActions) {
	rpc.Handle(reg, koewire.RPCEngineUpdateApply, func(c rpc.Call, p *koewire.EngineUpdateApplyParams) (*koewire.EngineUpdateApplyResult, error) {
		if a == nil {
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the engine's updates are not available")
		}
		return a.UpdateApply(c, p)
	})
	rpc.Handle(reg, koewire.RPCEngineRestartWhenIdle, func(c rpc.Call, p *koewire.EngineRestartWhenIdleParams) (*koewire.EngineRestartWhenIdleResult, error) {
		if a == nil {
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the engine cannot restart itself")
		}
		return a.RestartWhenIdle(c, p)
	})
}

// updateStatus is engine.update_status.
func (s *Server) updateStatus(rpc.Call, *koewire.EngineUpdateStatusParams) (*koewire.EngineUpdateStatusResult, error) {
	u := s.updates.Load()
	if u == nil {
		return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "the engine's updates are not available", texts.UpdateStatusUnavailable())
	}
	return UpdateStatusResult(u.Status()), nil
}

// UpdateStatusResult is st on the wire.
func UpdateStatusResult(st updater.Status) *koewire.EngineUpdateStatusResult {
	out := &koewire.EngineUpdateStatusResult{Installed: st.Installed, Channel: release.Channel}
	flag := func(b bool) *bool {
		if !b {
			return nil
		}
		return &b
	}
	ms := func(t time.Time) *int64 {
		if t.IsZero() {
			return nil
		}
		v := t.UnixMilli()
		return &v
	}
	if st.Available != "" {
		v := st.Available
		out.Available = &v
	}
	out.Held = flag(st.Held)
	out.WaitingIdle = flag(st.WaitingIdle)
	out.RestartRequested = flag(st.RestartRequested)
	out.Applying = flag(st.Applying)
	if h := st.Holders; h != nil {
		out.Holders = &koewire.EngineUpdateHolders{TurnSessions: h.Turns, RequestSessions: h.Requests, RunningPlans: h.Plans}
		if h.PlanAgents > 0 {
			n := int64(h.PlanAgents)
			out.Holders.PlanAgents = &n
		}
	}
	out.Supervised = flag(st.Supervised)
	out.LastCheckAt = ms(st.LastCheck)
	out.NextCheckAt = ms(st.NextCheck)
	if e := st.LastError; e != nil {
		out.LastError = &koewire.EngineUpdateError{Kind: UpdateErrorKind(e.Kind), Message: e.Message, At: e.At.UnixMilli()}
	}
	if r := st.LastRollback; r != nil {
		out.LastRollback = &koewire.EngineUpdateRollback{
			Version: r.Version, RestoredTo: r.RestoredTo, Reason: koewire.EngineUpdateRollbackReason(r.Reason),
			Attempts: int64(r.Attempts), At: r.At.UnixMilli(),
		}
	}
	if st.Disabled != 0 {
		d := koewire.EngineUpdateDisabledNotConfigured
		switch st.Disabled {
		case updater.ErrManagedByApp:
			d = koewire.EngineUpdateDisabledManagedByApp
		case updater.ErrDevBuild:
			d = koewire.EngineUpdateDisabledDevBuild
		}
		out.Disabled = &d
	}
	return out
}

// UpdateErrorKind is the wire kind of an update failure; the kinds that
// are no failure of a check or an update (the updater off, an update
// pending) are other.
func UpdateErrorKind(k updater.Kind) koewire.EngineUpdateErrorKind {
	switch k {
	case updater.ErrFetch, updater.ErrBadSignature, updater.ErrBadManifest, updater.ErrWrongChannel,
		updater.ErrNoPlatform, updater.ErrNotWritable, updater.ErrDownload, updater.ErrSize,
		updater.ErrHash, updater.ErrPreflight, updater.ErrInstall:
		return koewire.EngineUpdateErrorKind(k.String())
	}
	return koewire.EngineUpdateErrorKindOther
}

// NoticeUpdateAvailable tells the KoeWire clients that version is out
// (engine.notice, level info, update_available_notice).
func (s *Server) NoticeUpdateAvailable(version string) error {
	return s.Publish(session.Topic{Kind: session.TopicEngine},
		&koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.UpdateAvailableNotice(version)})
}
