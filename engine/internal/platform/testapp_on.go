// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build koecode_testapp

package platform

// TestAppBuild is true in a build with the koecode_testapp tag, which takes
// the Mac app's test host for the Mac app (codesign_testapp.go). Only the
// app's tests use such a build: release builds never take the tag
// (scripts/build.sh, packaging/publish.sh), and scripts/testapp-check.sh
// checks that a release binary refuses the test host.
const TestAppBuild = true
