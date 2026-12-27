// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

// Package billingapi defines shared JSON responses for account clients.
package billingapi

// Subscription is an account's subscription. Plan and CurrentPeriodEnd are
// absent while Status is none.
type Subscription struct {
	Status            string `json:"status"`
	Plan              string `json:"plan,omitempty"`
	CurrentPeriodEnd  int64  `json:"current_period_end,omitempty"`
	CancelAtPeriodEnd bool   `json:"cancel_at_period_end"`
}

// LoginStart is the answer of POST /v1/app/login/start, the same for
// every address.
type LoginStart struct {
	ExpiresAt int64 `json:"expires_at"`
}

// Portal is the answer of POST /v1/app/portal.
type Portal struct {
	URL string `json:"url"`
}

// PublishedKey is one of the service's signing keys, as GET /v1/keys
// publishes it: its key id and the ed25519 public key in
// signed.FormatPublicKey's form.
type PublishedKey struct {
	KeyID     string `json:"kid"`
	PublicKey string `json:"public_key"`
}

// Keys is the answer of GET /v1/keys.
type Keys struct {
	Keys     []PublishedKey `json:"keys"`
	Audience string         `json:"audience"`
}

// ReadyFile holds the account endpoint, audience and public keys a test
// client needs to connect to a loopback service.
type ReadyFile struct {
	BaseURL  string         `json:"base_url"`
	Audience string         `json:"audience"`
	Keys     []PublishedKey `json:"keys"`
}
