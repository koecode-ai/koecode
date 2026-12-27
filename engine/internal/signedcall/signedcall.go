// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package signedcall is the engine's client of the services that take
// signed requests:
// the subscription service and the push relay. Every request is signed
// with the engine's identity key for the service's audience, over the
// exact body bytes; an error answer is read as the contract's error body.
//
// It logs the call's path, its HTTP status and the service's error code;
// never a header, a body nor a URL with a query.
package signedcall

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"koecode.ai/signed"
)

// MaxAnswer bounds what the engine reads of an answer of a service.
const MaxAnswer = 1 << 20

// CodeClockSkew is the contract's error code of a request dated outside
// the service's skew: the client corrects its time by server_time and
// repeats the request once.
const CodeClockSkew = "clock_skew"

// Identity is the engine's identity key: *identity.Identity.
type Identity interface {
	Current() (*ecdsa.PrivateKey, *x509.Certificate)
}

// Logger is the part of slog.Logger the client uses.
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
}

// Client sends signed requests to one service. It is safe for concurrent
// use once built.
type Client struct {
	// Name prefixes the log lines ("pro", "push relay").
	Name string
	// Base is the service's base URL, without a trailing slash.
	Base string
	// Audience is the service's canonical host name: the audience every
	// request is signed for.
	Audience string
	HTTP     *http.Client
	Identity Identity
	// Wall is the system clock.
	Wall func() time.Time
	Log  Logger

	mu sync.Mutex
	// offset corrects the system clock by the service's: set by a
	// clock_skew answer (server_time − the engine's time) and kept for the
	// later requests of this run. It only dates the engine's requests:
	// server_time is unsigned, so it never reaches a trusted clock.
	offset time.Duration
}

// ServiceError is an error answer of a service: its HTTP status and its
// error body.
type ServiceError struct {
	Status     int
	Code       string
	Reason     string        // not_entitled
	RetryAfter time.Duration // the body's retry_after or the Retry-After header
	ServerTime time.Time     // clock_skew
	Limit      int           // installation_limit: the account's app limit, 0 when absent
}

func (e *ServiceError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("service answered %d %s (%s)", e.Status, e.Code, e.Reason)
	}
	return fmt.Sprintf("service answered %d %s", e.Status, e.Code)
}

// UnreachableError is a call that got no answer of the service it can
// use: the network, an answer cut or malformed, or one the caller could
// not use.
type UnreachableError struct{ Why string }

func (e *UnreachableError) Error() string { return "service unreachable: " + e.Why }

// errorAnswer is the error body of the contract.
type errorAnswer struct {
	Error struct {
		Code       string `json:"code"`
		Message    string `json:"message"`
		Reason     string `json:"reason"`
		ServerTime int64  `json:"server_time"`
		RetryAfter int64  `json:"retry_after"`
		Limit      int64  `json:"limit"`
	} `json:"error"`
}

// Call sends one signed request and decodes a 2xx answer into out (when
// not nil). On clock_skew it corrects its time by server_time and repeats
// once (the contract). Errors are *ServiceError (an error answer) or
// *UnreachableError (no usable answer).
func (c *Client) Call(ctx context.Context, method, path string, body []byte, out any) error {
	return c.CallLogged(ctx, method, path, path, body, out)
}

// CallLogged is Call with the path as the log names it (logPath): the
// template of a path that holds an id, so the id never reaches a log line.
func (c *Client) CallLogged(ctx context.Context, method, path, logPath string, body []byte, out any) error {
	err := c.once(ctx, method, path, logPath, body, out)
	var se *ServiceError
	if errors.As(err, &se) && se.Code == CodeClockSkew && !se.ServerTime.IsZero() {
		c.mu.Lock()
		c.offset = se.ServerTime.Sub(c.Wall())
		c.mu.Unlock()
		err = c.once(ctx, method, path, logPath, body, out)
	}
	return err
}

// Now is the client's time: the system clock corrected by the service's.
func (c *Client) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Wall().Add(c.offset)
}

func (c *Client) once(ctx context.Context, method, path, logPath string, body []byte, out any) error {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return &UnreachableError{Why: "bad service URL"}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	key, _ := c.Identity.Current()
	if key == nil {
		return &UnreachableError{Why: "no identity key"}
	}
	if err := signed.SignRequest(req, body, key, c.Audience, c.Now()); err != nil {
		return &UnreachableError{Why: "signing: " + err.Error()}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// *url.Error repeats the URL; only its cause is told.
		why := err
		var ue *url.Error
		if errors.As(err, &ue) {
			why = ue.Err
		}
		c.Log.Info(c.Name+": service not reached", "call", logPath, "error", why.Error())
		return &UnreachableError{Why: why.Error()}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer))
	if err != nil {
		c.Log.Info(c.Name+": service answer cut", "call", logPath, "status", resp.StatusCode)
		return &UnreachableError{Why: "reading the answer"}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			c.Log.Warn(c.Name+": malformed service answer", "call", logPath, "status", resp.StatusCode)
			return &UnreachableError{Why: "malformed answer"}
		}
		return nil
	}
	se := &ServiceError{Status: resp.StatusCode}
	var ea errorAnswer
	if json.Unmarshal(data, &ea) == nil {
		se.Code, se.Reason = ea.Error.Code, ea.Error.Reason
		if ea.Error.ServerTime > 0 {
			se.ServerTime = time.Unix(ea.Error.ServerTime, 0)
		}
		if ea.Error.RetryAfter > 0 {
			se.RetryAfter = time.Duration(ea.Error.RetryAfter) * time.Second
		}
		if ea.Error.Limit > 0 {
			se.Limit = int(ea.Error.Limit)
		}
	}
	if d := RetryAfterHeader(resp.Header.Get("Retry-After"), c.Wall()); d > 0 {
		se.RetryAfter = d
	}
	// The service's message is English for logs and carries no secret
	// (the contract); it goes only here, next to its code.
	c.Log.Info(c.Name+": service refused", "call", logPath, "status", resp.StatusCode,
		"error", se.Code, "reason", se.Reason, "message", truncate(ea.Error.Message, 200))
	return se
}

// RetryAfterHeader reads Retry-After: seconds, or an HTTP date.
func RetryAfterHeader(h string, now time.Time) time.Duration {
	if h == "" {
		return 0
	}
	if n, err := strconv.ParseInt(h, 10, 64); err == nil {
		if n <= 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
