// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"koecode.ai/engine/internal/signedcall"
)

// The relay's routes (docs/push.md, «Requests»).
const pathSend = "/v1/send"

// The platforms of a destination (contract, «POST /v1/register»). Its APNs
// environments are signed.APNsEnvironments.
const (
	platformAPNs = "apns"
	platformFCM  = "fcm"
)

// The kinds of a send.
const (
	kindAlert    = "alert"
	kindResolved = "resolved"
)

// The per-item results of a send.
const (
	ResultSent          = "sent"
	ResultUnregistered  = "unregistered"
	ResultInvalidPermit = "invalid_permit"
	ResultRejected      = "rejected"
	ResultFailed        = "failed"
)

// The results the engine gives a device nothing was sent to.
const (
	ResultNoPermit    = "no_permit"
	ResultNotEntitled = "not_entitled"
	ResultUnreachable = "unreachable"
)

// The request errors the engine tells apart.
const (
	codeReplayed    = "replayed"
	codeNotEntitled = "not_entitled"
	codeRateLimited = "rate_limited"
)

// client is the engine's side of the relay: every send signed with the
// identity key for the relay's audience, with the devices' permits for
// this engine.
type client struct{ sc *signedcall.Client }

type sendItem struct {
	Permit  json.RawMessage `json:"permit"`
	Payload string          `json:"payload"`
}

type sendRequest struct {
	Kind  string     `json:"kind"`
	Items []sendItem `json:"items"`
}

// itemResult is one result of a send.
type itemResult struct {
	Result     string `json:"result"`
	Retryable  bool   `json:"retryable,omitempty"`
	RetryAfter int64  `json:"retry_after,omitempty"`
}

type sendAnswer struct {
	Results []itemResult `json:"results"`
}

// call is one signed request; a replayed answer (the same nonce reached
// the same instance twice) is signed again with a fresh nonce, once.
func (c *client) call(ctx context.Context, path string, req, out any) error {
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("pushrelay: %w", err)
	}
	err = c.sc.Call(ctx, http.MethodPost, path, body, out)
	if se, ok := errors.AsType[*signedcall.ServiceError](err); ok && se.Code == codeReplayed {
		err = c.sc.Call(ctx, http.MethodPost, path, body, out)
	}
	return err
}

// send is POST /v1/send: one result per item, in their order.
func (c *client) send(ctx context.Context, kind string, items []sendItem) ([]itemResult, error) {
	var a sendAnswer
	if err := c.call(ctx, pathSend, sendRequest{Kind: kind, Items: items}, &a); err != nil {
		return nil, err
	}
	if len(a.Results) != len(items) {
		return nil, &signedcall.UnreachableError{Why: "answer without a result per item"}
	}
	return a.Results, nil
}
