// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// DefaultModelRetries counts consecutive retries announced by Codex.
// A healthy model can stream a whole command before the app-server
// reports anything, so silence alone never interrupts the turn.
const DefaultModelRetries = 4

// Only the ordered notification handler accesses this counter.
type stall struct {
	limit   int
	turn    string
	retries int
}

// observe returns the last retry's error once, at the limit.
func (w *stall) observe(thread, turn, method string, raw json.RawMessage) (koewire.Text, provider.ExternalCause) {
	if turn != w.turn {
		w.turn, w.retries = turn, 0
	}
	if turn == "" || thread == "" || w.limit <= 0 || w.retries >= w.limit {
		return koewire.Text{}, ""
	}
	if method == protocol.MethodError {
		var n protocol.ErrorNotification
		if json.Unmarshal(raw, &n) == nil && n.WillRetry && n.ThreadID == thread && n.TurnID == turn {
			w.retries++
			if w.retries == w.limit {
				return texts.CodexModelUnreachable(strings.TrimSpace(n.Error.Message)), turnErrorCause(n.Error)
			}
		}
	} else if w.retries > 0 && (strings.HasPrefix(method, "item/") || method == protocol.MethodThreadTokenUsageUpdated) {
		// A new prompt is user input, not an answer from the model.
		var n struct {
			ThreadID string `json:"threadId"`
			TurnID   string `json:"turnId"`
			Item     struct {
				Type string `json:"type"`
			} `json:"item"`
		}
		if json.Unmarshal(raw, &n) == nil && n.ThreadID == thread && n.TurnID == turn && n.Item.Type != string(protocol.ThreadItemTypeUserMessage) {
			w.retries = 0
		}
	}
	return koewire.Text{}, ""
}

// stopStalled stops a turn whose model cannot be reached, by Codex's own
// signal (its retries): its error, of the retries' cause, and
// turn/interrupt, called with ctx (the handler's from the handler).
// Codex's end of the turn ends it for the session as a failed turn, which
// blocks the session with that cause.
func (s *session) stopStalled(ctx context.Context, turn string, message koewire.Text, cause provider.ExternalCause) {
	s.log.Warn("codex: the model cannot be reached, stopping the turn", "turn", turn, "error", message.Text, "cause", cause)
	s.mapper.markStopped(turn)
	s.Emit(provider.Event{Kind: provider.EvFailed, Error: message, AgentSessionID: s.AgentSessionID(),
		External: cause, RetryAt: s.mapper.retryAt(cause)})
	if err := s.interrupt(ctx, s.AgentSessionID(), turn); err != nil {
		s.log.Debug("codex: turn/interrupt of a stopped turn failed", "err", err)
	}
}
