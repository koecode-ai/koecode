// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"flag"
	"fmt"

	"koecode.ai/engine/internal/platform"
)

// runConsoleProbe is `koecode console-probe --pid <pid>`, which a terminal
// starts on Windows to know whether its program reads its input
// (platform.RunConsoleProbe): it attaches to the console of pid and
// answers each byte of its stdin with one of the console's state.
func runConsoleProbe(args []string, stdio Stdio) int {
	fs := flag.NewFlagSet("console-probe", flag.ContinueOnError)
	fs.SetOutput(stdio.Err)
	pid := fs.Int("pid", 0, "a process attached to the console")
	if fs.Parse(args) != nil || *pid <= 0 || fs.NArg() != 0 {
		return 2
	}
	if err := platform.RunConsoleProbe(*pid, stdio.In, stdio.Out); err != nil {
		fmt.Fprintln(stdio.Err, "koecode console-probe:", err)
		return 1
	}
	return 0
}
