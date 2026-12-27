// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command koegen generates the protocol code, the docs and the generated
// sections of the AsyncAPI documents from the published schemas (see
// internal/koegen).
//
// Run it from the module root:
//
//	go run ./cmd/koegen          # regenerate everything
//	go run ./cmd/koegen -check   # exit 1 if the committed code differs from the schema
package main

import (
	"os"

	"koecode.ai/engine/internal/koegen"
)

func main() {
	os.Exit(koegen.Run(os.Args[1:], os.Stdout, os.Stderr))
}
