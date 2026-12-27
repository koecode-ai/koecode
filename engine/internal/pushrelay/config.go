// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"strings"

	"koecode.ai/signed"
)

// testRelayValue is replaced by config_testkey.go in binaries built with
// the koecode_testkey tag: the URL and audience stamped into them with
// -ldflags -X, and test true. A test build uses only those. A release
// binary has no such values and no way to set them.
var testRelayValue = func() (url, audience string, test bool) { return "", "", false }

// Config is the push relay a binary was built with. No flag, variable or
// file changes it; tests pass their fake relay as a value.
type Config struct {
	// BaseURL is the relay's base URL, without a trailing slash.
	BaseURL string
	// Audience is the relay's canonical host name, the audience of every
	// signed request. Never billing's: a request signed for one service
	// never passes at another.
	Audience string
}

// Configured reports whether the binary has a relay.
func (c Config) Configured() bool { return c.BaseURL != "" && c.Audience != "" }

// Compiled is the relay compiled into this binary, or what a
// koecode_testkey build had stamped into it.
func Compiled() Config {
	url, aud, test := testRelayValue()
	if !test {
		// The release relay: its one source is the signed module, which the
		// apps read too (assets/pro/services.json).
		url, aud = signed.ReleasePushRelayURL, signed.ReleasePushRelayAudience
	}
	return Config{BaseURL: strings.TrimRight(url, "/"), Audience: aud}
}
