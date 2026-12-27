// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build koecode_testkey

package updater

import "time"

// testKey is the base64 test public key, stamped at build time:
//
//	go build -tags koecode_testkey \
//	  -ldflags "-X koecode.ai/engine/internal/updater.testKey=$(cat test.pub)" ./cmd/koecode
//
// It only exists in binaries built with the koecode_testkey tag, which
// release builds (scripts/build.sh, the release workflow) never use.
var testKey string

// testDeadline shortens the watchdog's deadline of a test build (a Go
// duration, "5s"), stamped as testKey with
// -X koecode.ai/engine/internal/updater.testDeadline=5s, so the end-to-end
// tests of the rollback do not wait 60 s (only tests shorten it).
var testDeadline string

// testCheck makes a test build's update checks come this long after the
// start and every this long (a Go duration, "1s"), stamped as testDeadline
// with -X koecode.ai/engine/internal/updater.testCheck=1s (only tests
// shorten the interval).
var testCheck string

// testFault makes a test build fail on purpose in serve, right after the
// update marker is read (FaultExit, FaultHang), stamped as testDeadline with
// -X koecode.ai/engine/internal/updater.testFault=exit: the bad version B of
// the end-to-end tests of the rollback.
var testFault string

// TestFault is the fault stamped into this test build: FaultExit,
// FaultHang, FaultFlags or "".
func TestFault() string { return testFault }

func init() {
	testCheckValue = func() time.Duration {
		d, err := time.ParseDuration(testCheck)
		if err != nil {
			return 0
		}
		return d
	}
	testKeyValue = func() string { return testKey }
	testDeadlineValue = func() time.Duration {
		d, err := time.ParseDuration(testDeadline)
		if err != nil {
			return 0
		}
		return d
	}
}
