// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

func init() { RegisterCode(ids.ErrTaken, koewire.RPCErrorCodeConflict) }

// NewID is the id a client gave to what it creates, normalized; "" when it
// gave none, for the engine to make it. One that is not a UUID is
// invalid_params.
func NewID(id *string) (string, error) {
	if id == nil {
		return "", nil
	}
	if !ids.IsUUID(*id) {
		return "", Errorf(koewire.RPCErrorCodeInvalidParams, "id: not a UUID: %q", *id)
	}
	return ids.Norm(*id), nil
}
