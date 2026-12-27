// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"reflect"
	"slices"
	"testing"
)

// The session's effort goes to the CLI as --effort; none, no
// option. The catalogue lists the CLI's levels.
func TestEffortArg(t *testing.T) {
	argv := BuildCommand(CommandConfig{Shell: "/bin/sh", Effort: "high"}).Argv
	if !reflect.DeepEqual(argv, []string{"claude", "--effort", "high"}) {
		t.Fatalf("argv = %q", argv)
	}
	if argv := BuildCommand(CommandConfig{Shell: "/bin/sh", Effort: "  "}).Argv; slices.Contains(argv, "--effort") {
		t.Fatalf("blank effort: argv = %q", argv)
	}
	ids := []string{}
	for _, e := range Efforts() {
		ids = append(ids, e.ID)
	}
	if !reflect.DeepEqual(ids, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("efforts %v", ids)
	}
}
