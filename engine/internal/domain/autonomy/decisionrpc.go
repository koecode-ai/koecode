// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"errors"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The KoeWire methods of the decision inbox and of «What
// Koe did». Every call is the user's: an answer
// is saved with the name of the device that gave it.

// DecisionRPCDeps are what the methods use.
type DecisionRPCDeps struct {
	Service *DecisionService
	// Log is read by autonomy_log.list (nil: the log is empty).
	Log *AutonomyLog
	// Origin is who sends call c, by the server's one rule for a device
	// against a local client (the one session.send uses): an answer from a
	// device is saved with the device's id. Nil: answers are saved with no
	// device id.
	Origin func(c rpc.Call) provenance.Origin
}

// answerSource is who answers through call c: the name the answer is saved
// with and, from origin, the device's id when the connection is a device's.
func answerSource(c rpc.Call, origin func(rpc.Call) provenance.Origin) AnswerSource {
	from := AnswerSource{Device: DeviceName(c.Principal)}
	if origin == nil {
		return from
	}
	if o := origin(c); o.Kind == provenance.KindDevice {
		from.DeviceID = o.DeviceID
	}
	return from
}

// RegisterDecisions registers decision.list, decision.answer,
// decision.pause, autonomy_log.list and autonomy_log.disagree in reg. The registry checks the role.
func RegisterDecisions(reg *rpc.Registry, d DecisionRPCDeps) {
	svc := d.Service
	rpc.Handle(reg, koewire.RPCDecisionList, func(_ rpc.Call, p *koewire.DecisionListParams) (*koewire.DecisionListResult, error) {
		items := svc.List(p.IncludeClosed != nil && *p.IncludeClosed)
		out := make([]koewire.Decision, len(items))
		for i, it := range items {
			out[i] = DecisionToKoeWire(it)
		}
		return &koewire.DecisionListResult{Decisions: out, KoePaused: svc.Paused()}, nil
	})
	rpc.Handle(reg, koewire.RPCDecisionAnswer, func(c rpc.Call, p *koewire.DecisionAnswerParams) (*koewire.DecisionAnswerResult, error) {
		if !ids.IsUUID(p.DecisionID) {
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "`decision_id` is not a UUID: %q", p.DecisionID)
		}
		var option *int
		if p.OptionIndex != nil {
			o := int(*p.OptionIndex)
			option = &o
		}
		text := ""
		if p.Text != nil {
			text = *p.Text
		}
		d, err := svc.AnswerFrom(p.DecisionID, option, text, answerSource(c, d.Origin))
		if err != nil {
			return nil, decisionRPCError(svc, p.DecisionID, err)
		}
		return &koewire.DecisionAnswerResult{Decision: DecisionToKoeWire(d)}, nil
	})
	rpc.Handle(reg, koewire.RPCDecisionPause, func(_ rpc.Call, p *koewire.DecisionPauseParams) (*koewire.DecisionPauseResult, error) {
		changed, err := svc.SetPaused(p.Paused, ByClient)
		if err != nil {
			return nil, err
		}
		return &koewire.DecisionPauseResult{KoePaused: svc.Paused(), Changed: changed}, nil
	})

	items := func() ([]LogItem, error) {
		if d.Log == nil {
			return nil, nil
		}
		entries, err := d.Log.Entries()
		if err != nil {
			return nil, err
		}
		return LogItems(entries, svc.LogLookup()), nil
	}
	find := func(id string) (LogItem, error) {
		all, err := items()
		if err != nil {
			return LogItem{}, err
		}
		it, ok := FindLogItem(all, id)
		if !ok {
			return LogItem{}, rpc.Errorf(koewire.RPCErrorCodeNotFound, "no item %q in the autonomy log", id)
		}
		return it, nil
	}
	rpc.Handle(reg, koewire.RPCAutonomyLogList, func(_ rpc.Call, p *koewire.AutonomyLogListParams) (*koewire.AutonomyLogListResult, error) {
		all, err := items()
		if err != nil {
			return nil, err
		}
		var before *time.Time
		if p.Before != nil {
			t := time.UnixMilli(*p.Before)
			before = &t
		}
		page, more := LogPage(all, before, LogPageSize)
		out := make([]koewire.AutonomyLogItem, len(page))
		for i, it := range page {
			out[i] = LogItemToKoeWire(it)
		}
		return &koewire.AutonomyLogListResult{Items: out, HasMore: more}, nil
	})
	rpc.Handle(reg, koewire.RPCAutonomyLogDisagree, func(_ rpc.Call, p *koewire.AutonomyLogDisagreeParams) (*koewire.AutonomyLogDisagreeResult, error) {
		comment := strings.TrimSpace(p.Comment)
		if comment == "" {
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "`comment` is empty")
		}
		it, err := find(p.ItemID)
		if err != nil {
			return nil, err
		}
		svc.Tell(Disagreement(it, comment))
		return &koewire.AutonomyLogDisagreeResult{}, nil
	})
}

// DeviceName is the name an answer through KoeWire is saved with: the one the
// client gave in hello, else its kind.
func DeviceName(p *rpc.Principal) string {
	if p == nil {
		return "KoeCode"
	}
	if n := strings.TrimSpace(p.Client.DeviceName); n != "" {
		return n
	}
	if p.Client.Kind != "" {
		return string(p.Client.Kind)
	}
	return string(p.Role)
}

// decisionRPCError is a refusal of the book as KoeWire answers it: not_found
// for an unknown item, conflict for one already closed, invalid_params for
// the rest (an option out of range, an empty answer).
func decisionRPCError(svc *DecisionService, id string, err error) error {
	var de *DecisionError
	if !errors.As(err, &de) {
		return err
	}
	b := svc.Book()
	it, ok := b.Item(id)
	switch {
	case !ok:
		return rpc.Errorf(koewire.RPCErrorCodeNotFound, "%s", de.Message)
	case !it.IsOpen():
		return rpc.Errorf(koewire.RPCErrorCodeConflict, "%s", de.Message)
	}
	return rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%s", de.Message)
}
