// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Conversation is how a session of a provider with a server of its own
// opens its conversation: the saved one (ID, "" for none) reopened, else a
// new one. C is what the agent answers for a conversation it opened.
type Conversation[C any] struct {
	// Agent is the agent's name, for the status line.
	Agent string
	// ID is the saved conversation; "" opens a new one.
	ID string
	// HistoryOnly: the session is opened only to read the saved
	// conversation's history (provider.SessionConfig.HistoryOnly). It
	// creates no conversation.
	HistoryOnly bool
	// Reopen reopens conversation id.
	Reopen func(ctx context.Context, id string) (C, error)
	// NotFound tells whether an error of Reopen is the agent's answer for
	// a conversation it does not have: one specific code or status, never
	// a guess. An agent with no such answer has none (nil), and every
	// error of Reopen fails the open.
	NotFound func(error) bool
	// New opens a new conversation.
	New func(ctx context.Context) (C, error)
}

// Opened is the conversation OpenConversation opened.
type Opened[C any] struct {
	// Conv is the agent's answer; zero when nothing was opened.
	Conv C
	// Source is provider.SourceResume for the saved conversation reopened,
	// provider.SourceStartup for a new one, "" for none (a history read of
	// a conversation the agent does not have).
	Source string
	// unknown: the saved conversation was not found and a new one
	// started; agent names it.
	unknown bool
	agent   string
}

// OpenConversation is the one policy of the providers with a server of
// their own for a saved conversation: it is reopened; when the agent
// answers that it does not have it (NotFound), a new one starts and the
// session says so (Opened.Announce), never silently; a history read
// (HistoryOnly) then creates nothing. Every other error of Reopen fails
// the open with that error.
func OpenConversation[C any](ctx context.Context, c Conversation[C]) (Opened[C], error) {
	if c.ID != "" {
		conv, err := c.Reopen(ctx, c.ID)
		if err == nil {
			return Opened[C]{Conv: conv, Source: provider.SourceResume}, nil
		}
		if c.NotFound == nil || !c.NotFound(err) {
			return Opened[C]{}, err
		}
		if c.HistoryOnly {
			return Opened[C]{}, nil
		}
		conv, err = c.New(ctx)
		if err != nil {
			return Opened[C]{}, err
		}
		return Opened[C]{Conv: conv, Source: provider.SourceStartup, unknown: true, agent: c.Agent}, nil
	}
	if c.HistoryOnly {
		return Opened[C]{}, nil
	}
	conv, err := c.New(ctx)
	if err != nil {
		return Opened[C]{}, err
	}
	return Opened[C]{Conv: conv, Source: provider.SourceStartup}, nil
}

// Unknown tells whether the saved conversation was not found and a new
// one started in its place.
func (o Opened[C]) Unknown() bool { return o.unknown }

// Announce shows, once the new conversation was reported (EvStarted), the
// status line of a saved conversation the agent did not have
// (agent_conversation_unknown); it does nothing otherwise.
func (o Opened[C]) Announce(s *ServerSession) {
	if o.unknown {
		s.StatusLine(texts.AgentConversationUnknown(o.agent))
	}
}
