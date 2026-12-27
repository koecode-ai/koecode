// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenticons

import (
	"embed"
	"io/fs"
)

//go:embed icons
var embedded embed.FS

// Icons is the source folder itself, built into the package, so that a test elsewhere in the repository (the
// engine's coverage test) reads the same source without knowing where it lives.
var Icons fs.FS = mustSub(embedded, "icons")

func mustSub(fsys fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
