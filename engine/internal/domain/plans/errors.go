// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strconv"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A failure of a plan operation is an *rpc.Error:
//   - its code: not_found, invalid_params, conflict (a state that does not
//     allow it, open questions) or unavailable;
//   - Message, the English text agents get: MCP answers "<tool> failed:
//     <Message>";
//   - Detail, the reason as a Text a person reads (RpcError.detail); nil
//     when the code says enough.

// errPlanNotFound is the error of a plan that is not there.
func errPlanNotFound() *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeNotFound, "plan not found", texts.PlanErrorPlanNotFound())
}

// does not have, or repeat a number: the edits never leave one (the app has
// no text for it), so it is a bug of the caller.
func errBrokenGraph(detail string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "invalid plan: "+detail)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
