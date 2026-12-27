// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plantemplates

import (
	"embed"
	"io/fs"
)

// The templates built into the binary (builtin/), each in its folder as
// any other template is. They are the most general place: a template of
// the project or of the engine's data with the name of one stands for it.
//
//go:embed builtin
var builtIn embed.FS

// SoftwareFull is the built-in template of delicate software work.
const SoftwareFull = "software-full"

// BuiltIn is the place of the templates built into the binary.
func BuiltIn() Source {
	sub, err := fs.Sub(builtIn, "builtin")
	if err != nil {
		// fs.Sub refuses only a folder that is no path, and this one is.
		return Source{Origin: BuiltInOrigin}
	}
	return Source{Origin: BuiltInOrigin, FS: sub}
}
