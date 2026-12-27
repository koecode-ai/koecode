// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !koecode_testapp

package platform

// TestAppBuild is false in every build without the koecode_testapp tag
// (testapp_on.go): the Mac app is only the app signed for release.
const TestAppBuild = false
