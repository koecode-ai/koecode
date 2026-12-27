// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// maxHistoryPage caps chat.history's limit.
const maxHistoryPage = 1000

// SessionCallHooks is what the session methods of RegisterSessionCalls
// need from the server that serves them.
type SessionCallHooks struct {
	// Ctx is the context the calls act in: the engine's, not the caller's
	// (a prompt typed outlives its call). Background when nil.
	Ctx context.Context
	// Origin is who typed a prompt a caller sends; nil leaves it unset.
	Origin func(c rpc.Call) provenance.Origin
	// Sent is told of a prompt typed into a session, by its caller; nil:
	// nobody.
	Sent func(c rpc.Call, sessionID string)
}

// RegisterSessionCalls answers on reg the session methods that are the
// manager's alone: session.send, session.cancel, session.start, session.close,
// session.clear, session.set_permission_mode, session.move, session.delete,
// session.dismiss, permission.answer, question.answer and chat.history. The engine's Dispatcher and the
// session tests' bus client both serve them with it.
func RegisterSessionCalls(reg *rpc.Registry, m *session.Manager, h SessionCallHooks) {
	ctx := h.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	rpc.Handle(reg, koewire.RPCSessionSend, func(c rpc.Call, p *koewire.SessionSendParams) (*koewire.SessionSendResult, error) {
		if len(p.Images) == 0 && strings.TrimSpace(p.Text) == "" {
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, "empty prompt", texts.SessionEmptyPrompt())
		}
		pr := session.Prompt{Text: p.Text, Images: p.Images, Voice: p.Voice != nil, MessageID: p.MessageID, Hold: c.Ctx}
		if h.Origin != nil {
			pr.Origin = h.Origin(c)
		}
		if p.Voice != nil {
			pr.Language = p.Voice.Language
		}
		if err := m.Deliver(ctx, p.SessionID, pr); err != nil {
			if errors.Is(err, provider.ErrInputInUse) {
				return nil, rpc.Fail(koewire.RPCErrorCodeConflict, err.Error(), texts.SessionInputInUse())
			}
			if detail, ok := session.ImageFailure(err); ok {
				code := koewire.RPCErrorCodeInvalidParams
				if errors.Is(err, session.ErrSaveImage) {
					code = koewire.RPCErrorCodeInternal
				}
				return nil, rpc.Fail(code, err.Error(), detail)
			}
			return nil, err
		}
		if h.Sent != nil {
			h.Sent(c, p.SessionID)
		}
		return &koewire.SessionSendResult{ItemID: p.MessageID}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionCancel, func(_ rpc.Call, p *koewire.SessionCancelParams) (*koewire.SessionCancelResult, error) {
		return nil, m.Cancel(ctx, p.SessionID)
	})
	rpc.Handle(reg, koewire.RPCSessionStart, func(_ rpc.Call, p *koewire.SessionStartParams) (*koewire.SessionStartResult, error) {
		if p.IfOpen != nil && *p.IfOpen {
			m.Wake(p.SessionID)
			return &koewire.SessionStartResult{}, nil
		}
		err := m.Resume(ctx, p.SessionID)
		if ae, ok := errors.AsType[*session.KoeAgentError](err); ok {
			// Koe's agent is no longer available: which, and why.
			return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, err.Error(), ae.Text())
		}
		var se *provider.StartError
		if errors.As(err, &se) {
			// The agent did not start: why, for the person.
			return nil, rpc.Fail(koewire.RPCErrorCodeInternal, "cannot start the session: "+err.Error(), startFailedText(err))
		}
		return nil, err
	})
	rpc.Handle(reg, koewire.RPCSessionClose, func(_ rpc.Call, p *koewire.SessionCloseParams) (*koewire.SessionCloseResult, error) {
		return nil, m.Close(ctx, p.SessionID)
	})
	rpc.Handle(reg, koewire.RPCSessionClear, func(_ rpc.Call, p *koewire.SessionClearParams) (*koewire.SessionClearResult, error) {
		return nil, m.Clear(ctx, p.SessionID)
	})
	rpc.Handle(reg, koewire.RPCSessionSetPermissionMode, func(_ rpc.Call, p *koewire.SessionSetPermissionModeParams) (*koewire.SessionSetPermissionModeResult, error) {
		changed, err := m.SetPermissionMode(ctx, p.SessionID, p.PermissionMode, p.Continue != nil && *p.Continue)
		if me, ok := errors.AsType[*session.ModeError](err); ok {
			code := koewire.RPCErrorCodeInvalidParams
			switch me.Kind {
			case session.ModeUnsupported:
				code = koewire.RPCErrorCodeUnavailable
			case session.ModeBusy:
				code = koewire.RPCErrorCodeConflict
			}
			return nil, rpc.Fail(code, me.Error(), me.Detail)
		}
		if err != nil {
			return nil, err
		}
		return &koewire.SessionSetPermissionModeResult{Changed: changed}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionRename, func(_ rpc.Call, p *koewire.SessionRenameParams) (*koewire.SessionRenameResult, error) {
		if current, ok := m.Session(p.SessionID); ok && current.ProjectID != nil {
			if project, ok := m.Project(*current.ProjectID); ok && project.MainSessionID != nil && *project.MainSessionID == current.ID {
				return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, "rename the project instead", texts.SessionNameNotAllowed())
			}
		}
		err := m.RenameSession(p.SessionID, p.Name)
		if session.IsNameError(err) || errors.Is(err, session.ErrNoSessionName) || errors.Is(err, session.ErrOrchestratorName) {
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.SessionNameNotAllowed())
		}
		return nil, err
	})
	rpc.Handle(reg, koewire.RPCSessionMove, func(_ rpc.Call, p *koewire.SessionMoveParams) (*koewire.SessionMoveResult, error) {
		target := ""
		if p.ProjectID != nil {
			if target = *p.ProjectID; target == "" {
				return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, "project_id: empty")
			}
			if _, ok := m.Project(target); !ok {
				return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+target, texts.ProjectNotFound(target))
			}
		}
		err := m.MoveSession(p.SessionID, target)
		if errors.Is(err, session.ErrMainSession) || errors.Is(err, session.ErrOrchestratorProject) {
			return nil, rpc.New(koewire.RPCErrorCodeInvalidParams, err.Error())
		}
		return nil, err
	})
	rpc.Handle(reg, koewire.RPCSessionDelete, func(_ rpc.Call, p *koewire.SessionDeleteParams) (*koewire.SessionDeleteResult, error) {
		err := m.Delete(ctx, p.SessionID)
		if errors.Is(err, session.ErrOrchestratorDelete) {
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.KoeNotDeletable())
		}
		return nil, err
	})
	rpc.Handle(reg, koewire.RPCSessionDismiss, func(_ rpc.Call, p *koewire.SessionDismissParams) (*koewire.SessionDismissResult, error) {
		_, err := m.DismissAwaitingReply(p.SessionID)
		return nil, err
	})
	rpc.Handle(reg, koewire.RPCPermissionAnswer, func(_ rpc.Call, p *koewire.PermissionAnswerParams) (*koewire.PermissionAnswerResult, error) {
		a := provider.PermissionAnswer{
			Granted: p.Decision != koewire.PermissionAnswerParamsDecisionDeny,
			Always:  p.Decision == koewire.PermissionAnswerParamsDecisionAllowAlways,
		}
		if p.OptionID != nil {
			// The option chosen: the session follows it, not the decision.
			// An empty id names no option.
			if *p.OptionID == "" {
				return nil, fmt.Errorf("server: empty option_id: %w", provider.ErrInvalidAnswer)
			}
			a.OptionID = *p.OptionID
		} else if !p.Decision.Known() {
			// A newer client's decision, or none: never taken as consent.
			return nil, fmt.Errorf("server: unknown decision %q: %w", p.Decision, provider.ErrInvalidAnswer)
		}
		return nil, m.AnswerPermission(ctx, p.SessionID, p.RequestID, a)
	})
	rpc.Handle(reg, koewire.RPCQuestionAnswer, func(_ rpc.Call, p *koewire.QuestionAnswerParams) (*koewire.QuestionAnswerResult, error) {
		return nil, m.AnswerQuestion(ctx, p.SessionID, p.RequestID, int(p.QuestionIndex), int(p.OptionIndex))
	})
	rpc.Handle(reg, koewire.RPCChatImage, func(_ rpc.Call, p *koewire.ChatImageParams) (*koewire.ChatImageResult, error) {
		return m.ReadImage(p.SessionID, p.ImageID)
	})
	rpc.Handle(reg, koewire.RPCChatHistory, func(c rpc.Call, p *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		limit := 0
		if p.Limit != nil {
			limit = int(min(max(*p.Limit, 0), maxHistoryPage))
		}
		before, after := "", ""
		if p.Before != nil {
			before = *p.Before
		}
		if p.After != nil {
			after = *p.After
		}
		page, err := m.ChatHistoryWithBudget(c.Ctx, p.SessionID, before, after, limit, func(items []koewire.ChatItem, forward bool) int {
			return historyCount(items, forward, historyRoom(c.ResultBudget))
		})
		if err != nil {
			return nil, err
		}
		res := &koewire.ChatHistoryResult{Items: make([]koewire.ChatItem, len(page.Items)), HasMore: page.HasMore}
		for i, it := range page.Items {
			res.Items[i] = listedItem(it, historyRoom(c.ResultBudget))
		}
		if page.Reset {
			res.Reset = new(true)
		}
		if page.Cursor != "" {
			cur := page.Cursor
			res.Cursor = &cur
		}
		return res, nil
	})
	rpc.Handle(reg, koewire.RPCChatItem, func(c rpc.Call, p *koewire.ChatItemParams) (*koewire.ChatItemResult, error) {
		it, err := m.ChatItem(c.Ctx, p.SessionID, p.ItemID)
		if err != nil {
			return nil, err
		}
		return &koewire.ChatItemResult{Item: fitItem(it, rpc.Room(c.ResultBudget, itemOverhead))}, nil
	})
}

// historyRoom is what a page's items may take: the budget less the result keys,
// array header, flags and a cursor (boot UUID, position and revision).
func historyRoom(budget int) int { return rpc.Room(budget, 128) }

// historyCount is how many of the items fit in room bytes as the page lists
// them, one at least: a lone item is cut to fit.
func historyCount(items []koewire.ChatItem, forward bool, room int) int {
	left := room
	for n := range items {
		i := n
		if !forward {
			i = len(items) - 1 - n
		}
		it := listedItem(items[i], room)
		cost := itemCost(&it)
		if cost > left {
			return max(1, n)
		}
		left -= cost
	}
	return len(items)
}
