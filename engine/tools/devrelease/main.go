// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command devrelease is the old name of `releasetool dev` (package
// tools/releasetool/dev), with no code of its own. It stays only because
// desktop/scripts/package-gate.sh still builds ./tools/devrelease; delete
// this folder once that script builds ./tools/releasetool and runs
// `releasetool dev serve`.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"koecode.ai/engine/tools/releasetool/dev"
)

func main() {
	if err := dev.Run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(os.Stderr, "devrelease: %v\n", err)
		}
		os.Exit(1)
	}
}
