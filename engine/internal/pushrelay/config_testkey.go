// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build koecode_testkey

package pushrelay

// The push relay of a test build (a fake relay), stamped at build time:
//
//	go build -tags koecode_testkey -ldflags "\
//	  -X koecode.ai/engine/internal/pushrelay.testRelayURL=http://127.0.0.1:8300 \
//	  -X koecode.ai/engine/internal/pushrelay.testRelayAudience=push.test" ./cmd/koecode
//
// They only exist in binaries built with the koecode_testkey tag, which
// release builds never use. Without a URL the build has no relay.
var (
	testRelayURL      string
	testRelayAudience string
)

func init() {
	testRelayValue = func() (url, audience string, test bool) {
		return testRelayURL, testRelayAudience, true
	}
}
