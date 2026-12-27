// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo && !koecode_testapp

package platform

// testHostRequirement adds nothing to MacAppRequirement without the
// koecode_testapp tag (codesign_testapp.go).
const testHostRequirement = ""
