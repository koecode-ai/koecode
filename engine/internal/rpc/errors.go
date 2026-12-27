// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// internalMessage is what a caller is told of an error of no known kind; the
// detail goes to the log.
const internalMessage = "internal error"

// Error is an error a handler returns to answer with a given code. Message
// is in English (KoeWire messages are for logs; clients show their own text for
// the code, or for Detail when it has one).
type Error struct {
	Code    koewire.RPCErrorCode
	Message string
	// Detail is the concrete reason behind Code, as a Text a person reads
	// (RpcError.detail); nil when the code says enough. Build it with the
	// constructors of internal/wire/koewire/texts.
	Detail *koewire.Text
	// RetryAfter goes in retry_after_ms (with rate_limited).
	RetryAfter time.Duration

	// cause is what the error comes from, for errors.Is (the ctx error of
	// a Call that ran out of time).
	cause error
}

// Error is the English message (what an agent is told: the app's
// PlanEditError.message and mcpMessage), or the code when there is none.
func (e *Error) Error() string {
	if e.Message == "" {
		return string(e.Code)
	}
	return e.Message
}

// Unwrap is what the error comes from, if anything.
func (e *Error) Unwrap() error {
	return e.cause
}

// Errorf makes an *Error with a formatted message.
func Errorf(code koewire.RPCErrorCode, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// New makes an *Error whose code says enough: no Detail.
func New(code koewire.RPCErrorCode, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Fail makes an *Error with the reason a person reads: message, in
// English, for logs and agents, and detail (RpcError.detail), built with
// the constructors of internal/wire/koewire/texts.
func Fail(code koewire.RPCErrorCode, message string, detail koewire.Text) *Error {
	return &Error{Code: code, Message: message, Detail: &detail}
}

// sentinel is an error registered with RegisterCode.
type sentinel struct {
	err  error
	code koewire.RPCErrorCode
}

var (
	sentinelsMu sync.RWMutex
	sentinels   []sentinel
)

// RegisterCode says that an error that is (errors.Is) err answers with code;
// its message is the error's text, which must be in English. Packages call it
// from init or before serving (session.ErrNotFound → not_found…).
// Registering the same error again with the same code does nothing; with
// another code it panics, as does a nil error or an empty code.
func RegisterCode(err error, code koewire.RPCErrorCode) {
	if err == nil || code == "" {
		panic("rpc: RegisterCode needs an error and a code")
	}
	sentinelsMu.Lock()
	defer sentinelsMu.Unlock()
	for _, s := range sentinels {
		if s.err == err {
			if s.code != code {
				panic(fmt.Sprintf("rpc: RegisterCode(%v): already registered as %s, not %s", err, s.code, code))
			}
			return
		}
	}
	sentinels = append(sentinels, sentinel{err: err, code: code})
}

// Code is the rpc error code err answers with: the Code of an *Error in its
// chain, else the code registered for a sentinel it is, else internal. A nil
// error has no code ("").
func Code(err error) koewire.RPCErrorCode {
	if err == nil {
		return ""
	}
	e, _ := wireError(err)
	return e.Code
}

// wireError is the rpc_result error err answers with. known is false for an
// error of no known kind, answered as internal with a generic message: the
// caller logs its detail.
func wireError(err error) (e *koewire.RPCError, known bool) {
	if re, ok := errors.AsType[*Error](err); ok {
		e = &koewire.RPCError{Code: re.Code, Message: re.Message, Detail: re.Detail}
		if re.RetryAfter > 0 {
			ms := re.RetryAfter.Milliseconds()
			e.RetryAfterMs = &ms
		}
		return e, true
	}
	sentinelsMu.RLock()
	defer sentinelsMu.RUnlock()
	for _, s := range sentinels {
		if errors.Is(err, s.err) {
			return &koewire.RPCError{Code: s.code, Message: err.Error()}, true
		}
	}
	return &koewire.RPCError{Code: koewire.RPCErrorCodeInternal, Message: internalMessage}, false
}
