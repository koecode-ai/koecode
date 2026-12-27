// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"net/url"
	"strings"
	"testing"
)

// A release binary has the deployed relay, whose audience is its URL's
// host; a koecode_testkey build uses only what was stamped into it, so one
// without a stamped URL has none: it neither announces push_relay nor calls
// a relay. scripts/ci.sh runs this test with and without the tag.
func TestRelayConfig(t *testing.T) {
	c := Compiled()
	if testBuild {
		if c.Configured() {
			t.Fatalf("a test build without a stamped relay has one: %+v", c)
		}
	} else {
		if !c.Configured() {
			t.Fatal("a release build has no relay")
		}
		u, err := url.Parse(c.BaseURL)
		if err != nil || u.Scheme != "https" || u.Host != c.Audience || strings.Trim(u.Path, "/") != "" {
			t.Fatalf("the relay's URL is not https://<audience>: %+v", c)
		}
	}
	if _, _, test := testRelayValue(); test != testBuild {
		t.Fatalf("test values in a build with test %v", testBuild)
	}
	if (Config{BaseURL: "https://x"}).Configured() || (Config{Audience: "x"}).Configured() {
		t.Fatal("half a relay is a relay")
	}
	if c := (Config{BaseURL: "https://push.example/", Audience: "push.example"}); !c.Configured() {
		t.Fatal("a whole relay is not one")
	}
}
