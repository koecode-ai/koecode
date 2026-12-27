// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"errors"
	"fmt"
	"strings"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's footprint tools: supervise_session puts it without sending
// anything, release_session takes it off (and, with `stop`, stops the
// session). The rule and the log are Koe's step's
// (autonomy/koefootprint.go); send_message, answer_question,
// create_session and open_session put it too.

func (t *Tools) addFootprintTools() {
	ready := unless("Koe's footprint is not available", func() bool {
		return t.deps.Sessions != nil && t.deps.KoeSends != nil && t.deps.Messages != nil
	})
	t.funcs["supervise_session"] = jsonTool("supervise_session", []string{"session"}, ready, t.superviseSession)
	t.funcs["release_session"] = jsonTool("release_session", []string{"session"}, ready, t.releaseSession)
}

// isKoe tells whether Koe makes the call c, with its step at hand.
func (t *Tools) isKoe(c Call) bool {
	return c.Role == catalog.RoleOrchestrator && c.Session != "" && t.deps.KoeSends != nil
}

// footprintRequest is Koe's request to put its footprint on s by action,
// from the turn Koe is in.
func (t *Tools) footprintRequest(c Call, s koewire.Session, action autonomy.PlanAction) autonomy.FootprintRequest {
	return autonomy.FootprintRequest{SessionID: s.ID, FootprintTurn: t.koeFootprintTurn(c.Session),
		ByUser: t.turnByUser(c.Session), Action: action}
}

// resolveForKoe resolves the session Koe names, as send_message's `to`:
// its id, or why it names none.
func (t *Tools) resolveForKoe(query string) (id, unresolvedWhy string) {
	r := t.deps.Messages.Resolve(query)
	if r.Found {
		return r.Session.ID, ""
	}
	return "", rejection(messages.Result{Reason: unresolved(r), Candidates: r.Candidates}, query)
}

func (t *Tools) superviseSession(c Call, args Args) (map[string]any, error) {
	if !t.isKoe(c) {
		return nil, toolFailure("only Koe supervises sessions")
	}
	query := strings.TrimSpace(args.str("session"))
	if query == "" {
		return nil, toolFailure("missing `session`")
	}
	id, why := t.resolveForKoe(query)
	req := autonomy.FootprintRequest{SessionID: id, Unresolved: why, FootprintTurn: t.koeFootprintTurn(c.Session),
		ByUser: t.turnByUser(c.Session), Action: autonomy.ActionSuperviseSession}
	out := t.deps.KoeSends.PutFootprint(req)
	if out.Refusal != "" {
		return nil, toolFailure("supervise_session refused: " + out.Refusal + ". The attempt is recorded in the user's log.")
	}
	return map[string]any{"success": true, "session": out.Session, "koe_footprint": string(koewire.SessionKoeFootprintKoe),
		"note": "You look after '" + out.Session + "' now: its questions, blocks and turn ends come to you (its permissions go to the user). " +
			"Resolve each, hand it to the user (pass_question, post_decision) or release_session it; what you leave unresolved at the end of your turn goes to the user."}, nil
}

func (t *Tools) releaseSession(c Call, args Args) (map[string]any, error) {
	if !t.isKoe(c) {
		return nil, toolFailure("only Koe releases sessions")
	}
	query := strings.TrimSpace(args.str("session"))
	if query == "" {
		return nil, toolFailure("missing `session`")
	}
	stop, _ := args.boolOK("stop")
	id, why := t.resolveForKoe(query)
	var snap koewire.Session
	if why == "" {
		snap, _ = t.deps.Sessions.Session(id)
		if stop && isRunning(snap) && t.deps.Lifecycle == nil {
			return nil, toolFailure("stopping sessions is not available: call release_session without `stop`")
		}
		if busy := session.BusyReason(snap); stop && isRunning(snap) && busy != "" {
			return nil, toolFailure(fmt.Sprintf("'%s' is %s; stopping it now would cut that off. Release it without `stop`, or wait until it is idle.", snap.Name, busy))
		}
	}
	out := t.deps.KoeSends.ReleaseFootprint(id, why)
	if out.Refusal != "" {
		return nil, toolFailure("release_session refused: " + out.Refusal + ". The attempt is recorded in the user's log.")
	}
	note := "You no longer look after '" + out.Session + "': what it needs goes to the user."
	switch {
	case out.Taken:
		note = "The user had already taken '" + out.Session + "' over from you; it stays theirs."
	case !out.Released:
		note = "You did not look after '" + out.Session + "'; nothing changed."
	}
	res := map[string]any{"success": true, "session": out.Session, "note": note}
	if stop {
		stopped := "stopped"
		if isRunning(snap) {
			if err := t.deps.Lifecycle.Close(c.Ctx, snap.ID); err != nil && !errors.Is(err, session.ErrNotRunning) {
				return nil, toolFailure(fmt.Sprintf("released '%s', but it could not be stopped: %v", out.Session, err))
			}
		} else {
			stopped = "already stopped"
		}
		res["stopped"] = true
		res["note"] = note + " The session is " + stopped + "; it stays saved and open_session resumes it."
	}
	return res, nil
}
