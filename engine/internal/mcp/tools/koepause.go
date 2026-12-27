// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"errors"

	"koecode.ai/engine/internal/domain/autonomy"
)

// pause_koe, «Pause Koe» from Koe. Only the orchestrator's
// role sees it.

// Pause turns «Pause Koe» on or off (autonomy.DecisionService).
type Pause interface {
	SetPaused(paused bool, by autonomy.KoeActor) (bool, error)
}

// koeActor is who calls pause_koe from the session id: Koe in a turn the
// user opened, or Koe alone.
func (t *Tools) koeActor(sessionID string) autonomy.KoeActor {
	if t.turnByUser(sessionID) {
		return autonomy.ByUserTurn
	}
	return autonomy.ByKoe
}

func (t *Tools) addKoePauseTools() {
	t.funcs["pause_koe"] = jsonTool("pause_koe", nil, unless("«Pause Koe» is not available", func() bool { return t.deps.Pause != nil }), t.pauseKoe)
}

// pauseKoe runs pause_koe: Koe may pause itself any time, and resume only in a
// turn the user opened.
func (t *Tools) pauseKoe(c Call, args Args) (map[string]any, error) {
	paused, ok := args.boolOK("paused")
	if !ok {
		return nil, toolFailure("missing `paused` (true or false)")
	}
	if _, err := t.deps.Pause.SetPaused(paused, t.koeActor(c.Session)); err != nil {
		if errors.Is(err, autonomy.ErrResumeNeedsUser) {
			return nil, toolFailure(err.Error())
		}
		return nil, err
	}
	note := "Resumed."
	if paused {
		note = "Paused: what you queued for other sessions is dropped, nothing you send goes out and the events of your sessions go to the user, until the user resumes you."
	}
	return map[string]any{"success": true, "paused": paused, "note": note}, nil
}
