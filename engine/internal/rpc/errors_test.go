// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

var (
	errTestNotFound = errors.New("thing not found")
	errTestBusy     = errors.New("thing busy")
)

func init() {
	RegisterCode(errTestNotFound, koewire.RPCErrorCodeNotFound)
	RegisterCode(errTestBusy, koewire.RPCErrorCodeConflict)
}

func TestCode(t *testing.T) {
	cases := []struct {
		err  error
		want koewire.RPCErrorCode
	}{
		{nil, ""},
		{Errorf(koewire.RPCErrorCodeConflict, "late answer"), koewire.RPCErrorCodeConflict},
		{fmt.Errorf("answering: %w", Errorf(koewire.RPCErrorCodeUnavailable, "x")), koewire.RPCErrorCodeUnavailable},
		{errTestNotFound, koewire.RPCErrorCodeNotFound},
		{fmt.Errorf("session s1: %w", errTestNotFound), koewire.RPCErrorCodeNotFound},
		{fmt.Errorf("wrapped: %w", errTestBusy), koewire.RPCErrorCodeConflict},
		{errors.New("disk on fire"), koewire.RPCErrorCodeInternal},
	}
	for _, tc := range cases {
		if got := Code(tc.err); got != tc.want {
			t.Errorf("Code(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestRegisterCode(t *testing.T) {
	RegisterCode(errTestNotFound, koewire.RPCErrorCodeNotFound) // again, same code
	mustPanic(t, "already registered", func() { RegisterCode(errTestNotFound, koewire.RPCErrorCodeConflict) })
	mustPanic(t, "needs an error and a code", func() { RegisterCode(nil, koewire.RPCErrorCodeConflict) })
	mustPanic(t, "needs an error and a code", func() { RegisterCode(errTestBusy, "") })
}

func TestHandlerErrorsAreAnswered(t *testing.T) {
	reg, logs := newTestRegistry(t, nil)
	conn := newConn(t)
	errs := map[string]error{
		"rpc":      &Error{Code: koewire.RPCErrorCodeRateLimited, Message: "slow down", RetryAfter: 1500 * time.Millisecond, Detail: &koewire.Text{Code: "test_slow", Text: "Slow down."}},
		"sentinel": fmt.Errorf("session s1: %w", errTestNotFound),
		"other":    errors.New("open /secret/path: permission denied"),
	}
	Handle(reg, koewire.RPCChatHistory, func(_ Call, p *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		return nil, errs[p.SessionID]
	})

	reg.Dispatch(conn, device, history("1", "rpc"))
	r := conn.next(t)
	wantError(t, r, "1", koewire.RPCErrorCodeRateLimited)
	if r.Error.Message != "slow down" || r.Error.RetryAfterMs == nil || *r.Error.RetryAfterMs != 1500 {
		t.Errorf("error %+v", r.Error)
	}
	if d := r.Error.Detail; d == nil || d.Code != "test_slow" || d.Text != "Slow down." {
		t.Errorf("detail %+v", d)
	}

	reg.Dispatch(conn, device, history("2", "sentinel"))
	r = conn.next(t)
	wantError(t, r, "2", koewire.RPCErrorCodeNotFound)
	if r.Error.Message != "session s1: thing not found" || r.Error.Detail != nil {
		t.Errorf("message %q, detail %+v", r.Error.Message, r.Error.Detail)
	}

	reg.Dispatch(conn, device, history("3", "other"))
	r = conn.next(t)
	wantError(t, r, "3", koewire.RPCErrorCodeInternal)
	if r.Error.Message != internalMessage {
		t.Errorf("message %q, want the generic one", r.Error.Message)
	}
	if !strings.Contains(logs.String(), "permission denied") {
		t.Errorf("the detail of the internal error is not logged:\n%s", logs)
	}
	conn.none(t)
}
