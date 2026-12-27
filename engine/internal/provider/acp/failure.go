// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"errors"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// An ACP agent's failures that are not its own come as the error of
// session/prompt, and ACP's only structured one is authentication
// required (-32000): its credentials. Nothing else in the protocol says a
// usage limit, the service's failure or a retry (error.data is free
// text), so every other error is the agent's own, never a cause guessed
// from its words. A failure while the system's network is down is still
// held, by the plans' runner (printrun), naming no agent.

// promptFailed is the EvFailed of an error of session/prompt: with the
// credentials' cause for authentication required, else the agent's own
// error, with no cause.
func promptFailed(err error, conversation string) provider.Event {
	msg := err.Error()
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) && rpcErr.Message != "" {
		msg = rpcErr.Message
	}
	ev := provider.Event{Kind: provider.EvFailed, Error: texts.AgentError(msg), AgentSessionID: conversation}
	if rpcErr != nil && rpcErr.Code == codeAuthRequired {
		ev.External = provider.ExternalCredentials
	}
	return ev
}
