// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo && koecode_testapp

package platform

// testHostRequirement adds to MacAppRequirement the bundle ids of the app's
// test host (apple/scripts/run-mac-tests.sh: the app's id plus `.testhost`),
// signed ad hoc. With no anchor any process can claim them, which is why the
// koecode_testapp tag never ships.
const testHostRequirement = ` or identifier "ai.koecode.mac.testhost" or identifier "ai.koecode.macos.testhost"`
